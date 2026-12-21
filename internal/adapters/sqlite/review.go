package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/ports"
)

type reviewDB interface {
	transactions
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type ReviewStore struct {
	db      reviewDB
	observe func(context.Context, func(context.Context) error) error
}

func NewReviewStore(db reviewDB, observe func(context.Context, func(context.Context) error) error) ReviewStore {
	return ReviewStore{db: db, observe: observe}
}

func (s ReviewStore) run(ctx context.Context, call func(context.Context) error) error {
	if s.observe == nil {
		return call(ctx)
	}

	return s.observe(ctx, call)
}

const cardColumns = `SELECT q.id,q.tag_id,q.question,t.tag,a.answer,uq.is_edu,q.is_task,
	max(uq.total_shown,uq.total_correct+uq.total_wrong),uq.total_correct,uq.total_wrong,audio.tag_id IS NOT NULL
	FROM users_questions uq JOIN questions q ON q.id=uq.question_id
	JOIN tags t ON t.id=q.tag_id
	LEFT JOIN learner_tag_audio audio ON audio.learner_id=uq.user_id AND audio.tag_id=q.tag_id
	JOIN answers a ON a.question_id=q.id AND a.is_correct AND a.deleted_at IS NULL
	WHERE uq.user_id=?1 AND uq.deleted_at IS NULL AND q.deleted_at IS NULL`

func (s ReviewStore) Card(ctx context.Context, id learner.ID, question int64) (ports.Card, error) {
	var card ports.Card

	err := s.run(ctx, func(ctx context.Context) error {
		var err error

		card, err = readCard(s.db.QueryContext(ctx, cardColumns+` AND q.id=?2 LIMIT 2`, id, question))

		return err
	})

	return card, err
}

func (s ReviewStore) DueCard(ctx context.Context, id learner.ID, now time.Time, previousQuestion int64) (ports.Card, error) {
	var card ports.Card

	err := s.run(ctx, func(ctx context.Context) error {
		var err error

		card, err = readCard(s.db.QueryContext(ctx, cardColumns+` AND q.id=(
			SELECT qd.id FROM users_questions up JOIN questions qd ON qd.id=up.question_id
			JOIN tags td ON td.id=qd.tag_id
			WHERE up.user_id=?1 AND up.deleted_at IS NULL AND up.is_edu AND NOT up.is_pause
			AND up.time_repeat<=?2 AND NOT qd.is_task AND qd.deleted_at IS NULL
			AND NOT td.is_pause AND td.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM answers ad WHERE ad.question_id=qd.id AND ad.is_correct AND ad.deleted_at IS NULL)
			ORDER BY (qd.id=?3), random() LIMIT 1
		) LIMIT 2`, id, now, previousQuestion))
		if errors.Is(err, ports.ErrNotFound) {
			return nil
		}

		return err
	})
	if err == nil && card.ID == 0 {
		err = ports.ErrNotFound
	}

	return card, err
}

func readCard(rows *sql.Rows, err error) (ports.Card, error) {
	if err != nil {
		return ports.Card{}, err
	}

	defer rows.Close()

	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return ports.Card{}, err
		}

		return ports.Card{}, ports.ErrNotFound
	}

	var result ports.Card
	if err = rows.Scan(&result.ID, &result.TagID, &result.Text, &result.Tag, &result.Answer, &result.Active, &result.Task,
		&result.Shown, &result.Correct, &result.Wrong, &result.AudioEnabled); err != nil {
		return ports.Card{}, err
	}

	if rows.Next() {
		return ports.Card{}, ports.ErrAmbiguous
	}

	return result, rows.Err()
}

func (s ReviewStore) RecordShown(ctx context.Context, id learner.ID, card ports.Card) error {
	return s.run(ctx, func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, `UPDATE users_questions SET total_shown=max(total_shown+1,?3)
			WHERE user_id=?1 AND question_id=?2 AND deleted_at IS NULL`, id, card.ID, card.Shown+1)
		return err
	})
}

func (s ReviewStore) DueLearners(ctx context.Context, now time.Time) (ids []learner.ID, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT u.tg_user_id
			FROM users u JOIN users_questions uq ON uq.user_id=u.tg_user_id
			JOIN questions q ON q.id=uq.question_id JOIN tags t ON t.id=q.tag_id
			WHERE u.deleted_at IS NULL AND NOT u.block AND uq.deleted_at IS NULL AND uq.is_edu AND NOT uq.is_pause
			AND NOT q.is_task AND q.deleted_at IS NULL AND t.deleted_at IS NULL AND NOT t.is_pause AND uq.time_repeat<=?1`, now)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var id learner.ID
			if err = rows.Scan(&id); err != nil {
				return err
			}

			ids = append(ids, id)
		}

		return rows.Err()
	})

	return ids, err
}

func (s ReviewStore) Nearest(ctx context.Context, id learner.ID, now time.Time) (next time.Time, err error) {
	var scheduled sql.NullTime
	err = s.run(ctx, func(ctx context.Context) error {
		return s.db.QueryRowContext(ctx, `SELECT uq.time_repeat
			FROM users_questions uq JOIN questions q ON q.id=uq.question_id JOIN tags t ON t.id=q.tag_id
			WHERE uq.user_id=?1 AND uq.deleted_at IS NULL AND uq.is_edu AND NOT uq.is_pause
			AND NOT q.is_task AND q.deleted_at IS NULL AND NOT t.is_pause AND t.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM answers a WHERE a.question_id=q.id AND a.is_correct AND a.deleted_at IS NULL) ORDER BY uq.time_repeat LIMIT 1`,
			id).Scan(&scheduled)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil || !scheduled.Valid {
		return time.Time{}, err
	}
	if scheduled.Time.Before(now) {
		return now, nil
	}
	return scheduled.Time, nil
}

func (s ReviewStore) Apply(ctx context.Context, id learner.ID, rating ports.Rating, rate func(progress.State, bool) (progress.State, error)) (result progress.State, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		state, expected, err := lockProgress(ctx, tx, id, rating)
		if err != nil {
			return err
		}

		correct := rating.Correct
		if rating.PollID != "" {
			if !expected.Valid {
				return ports.ErrNotFound
			}

			correct = expected.Int64 == int64(rating.Option)
		}

		result, err = rate(state, correct)
		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `UPDATE users_questions SET
			total_correct=?2,total_wrong=?3,total_serial=?4,time_repeat=?5,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1`,
			state.ID, result.Correct, result.Wrong, result.Series, result.Next)
		if err != nil {
			return err
		}

		return tx.Commit()
	})

	return result, err
}

func lockProgress(ctx context.Context, tx *sql.Tx, id learner.ID, rating ports.Rating) (progress.State, sql.NullInt64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT uq.id,uq.question_id,uq.total_correct,uq.total_wrong,
		uq.total_serial,uq.time_repeat,uq.is_edu,uq.is_pause,uq.correct_answer
		FROM users_questions uq JOIN questions q ON q.id=uq.question_id
		WHERE uq.user_id=?1 AND uq.deleted_at IS NULL AND q.deleted_at IS NULL
		AND ((?2='' AND uq.question_id=?3) OR (?2<>'' AND uq.poll_id=?2))
		AND (NOT ?4 OR q.is_task)
		LIMIT 2`, id, rating.PollID, rating.QuestionID, rating.Practice)
	s := progress.State{LearnerID: id}

	var expected sql.NullInt64
	if err != nil {
		return s, expected, err
	}

	defer rows.Close()

	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return s, expected, err
		}

		return s, expected, ports.ErrNotFound
	}

	if err = rows.Scan(&s.ID, &s.QuestionID, &s.Correct, &s.Wrong, &s.Series, &s.Next, &s.Active, &s.Paused, &expected); err != nil {
		return s, expected, err
	}

	if rows.Next() {
		return s, expected, ports.ErrAmbiguous
	}

	return s, expected, rows.Err()
}

func (s ReviewStore) Drop(ctx context.Context, id learner.ID, question int64) error {
	return s.changeStatus(ctx, id, question, `UPDATE users_questions SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1`)
}

func (s ReviewStore) Toggle(ctx context.Context, id learner.ID, question int64) error {
	return s.changeStatus(ctx, id, question, `UPDATE users_questions SET is_edu=NOT is_edu,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1`)
}

func (s ReviewStore) changeStatus(ctx context.Context, id learner.ID, question int64, statement string) error {
	return s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		state, _, err := lockProgress(ctx, tx, id, ports.Rating{QuestionID: question})
		if err != nil {
			return err
		}

		if _, err = tx.ExecContext(ctx, statement, state.ID); err != nil {
			return err
		}

		return tx.Commit()
	})
}
