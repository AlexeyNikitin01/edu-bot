package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

type CatalogStore struct{ ReviewStore }

func NewCatalogStore(db reviewDB, observe func(context.Context, func(context.Context) error) error) CatalogStore {
	return CatalogStore{ReviewStore: NewReviewStore(db, observe)}
}

const ownedTag = `EXISTS (SELECT 1 FROM questions q JOIN users_questions uq ON uq.question_id=q.id
	WHERE q.tag_id=t.id AND q.deleted_at IS NULL AND uq.user_id=?1 AND uq.deleted_at IS NULL)`
const ownedQuestion = `EXISTS (SELECT 1 FROM users_questions own
	WHERE own.question_id=q.id AND own.user_id=?1 AND own.deleted_at IS NULL)`

func (s CatalogStore) Tags(ctx context.Context, id learner.ID, index int) (ports.Page[tag.TopicState], error) {
	return catalogPage(ctx, s.ReviewStore, index, ports.PageSize, `SELECT t.id,t.tag,t.is_pause,t.created_at FROM tags t WHERE t.deleted_at IS NULL AND `+ownedTag,
		"created_at DESC,id DESC", []any{id}, func(rows *sql.Rows) (tag.TopicState, error) {
			var t tag.TopicState

			var created any
			err := rows.Scan(&t.ID, &t.Name, &t.Paused, &created)

			return t, err
		})
}

func (s CatalogStore) Questions(ctx context.Context, id learner.ID, name string, index int) (ports.Page[ports.QuestionRow], error) {
	return catalogPage(ctx, s.ReviewStore, index, ports.QuestionPageSize, `SELECT q.id,q.question,uq.is_edu,q.created_at
		FROM questions q JOIN tags t ON t.id=q.tag_id
		JOIN users_questions uq ON uq.question_id=q.id
		WHERE uq.user_id=?1 AND t.tag=?2 AND q.deleted_at IS NULL AND uq.deleted_at IS NULL AND t.deleted_at IS NULL`,
		"created_at DESC,id DESC", []any{id, name}, func(rows *sql.Rows) (ports.QuestionRow, error) {
			var (
				q       ports.QuestionRow
				created any
			)

			err := rows.Scan(&q.ID, &q.Text, &q.Active, &created)

			return q, err
		})
}

func catalogPage[T any](ctx context.Context, store ReviewStore, index, size int, source, order string, args []any, scan func(*sql.Rows) (T, error)) (ports.Page[T], error) {
	page := ports.Page[T]{Index: index, Size: size}
	err := store.run(ctx, func(ctx context.Context) error {
		tx, err := store.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM ("+source+") matching", args...).Scan(&page.Total); err != nil {
			return err
		}

		if index >= page.Pages() || page.Total == 0 {
			return nil
		}

		rows, err := tx.QueryContext(ctx, "SELECT * FROM ("+source+") matching ORDER BY "+order+
			fmt.Sprintf(" LIMIT ?%d OFFSET ?%d", len(args)+1, len(args)+2),
			append(slices.Clone(args), page.Size, index*page.Size)...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			item, err := scan(rows)
			if err != nil {
				return err
			}

			page.Entries = append(page.Entries, item)
		}

		return rows.Err()
	})

	return page, err
}

func (s CatalogStore) Question(ctx context.Context, id learner.ID, q int64) (item ports.QuestionDetail, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()

		item, err = loadQuestion(ctx, tx, id, q)

		return err
	})

	return item, err
}

func loadQuestion(ctx context.Context, tx *sql.Tx, id learner.ID, q int64) (ports.QuestionDetail, error) {
	var (
		item   ports.QuestionDetail
		isTask bool
	)

	query := `SELECT q.id,q.question,q.tag_id,q.is_task,t.tag FROM questions q JOIN tags t ON t.id=q.tag_id
		WHERE q.id=?2 AND q.deleted_at IS NULL AND t.deleted_at IS NULL AND ` + ownedQuestion

	err := tx.QueryRowContext(ctx, query, id, q).Scan(&item.State.ID, &item.State.Text, &item.State.TagID, &isTask, &item.Tag)
	if err != nil {
		return item, missingCatalog(err)
	}

	item.State.Kind = question.Card
	if isTask {
		item.State.Kind = question.Task
	}

	rows, err := tx.QueryContext(ctx, `SELECT id,question_id,answer,is_correct,deleted_at IS NOT NULL
		FROM answers WHERE question_id=?1 ORDER BY id`, q)
	if err != nil {
		return item, err
	}
	defer rows.Close()

	for rows.Next() {
		var a question.Answer
		if err = rows.Scan(&a.ID, &a.QuestionID, &a.Text, &a.Correct, &a.Deleted); err != nil {
			return item, err
		}

		item.State.Answers = append(item.State.Answers, a)
	}

	return item, rows.Err()
}

func (s CatalogStore) Tag(ctx context.Context, id learner.ID, t int64) (item tag.TopicState, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		return missingCatalog(s.db.QueryRowContext(ctx, `SELECT t.id,t.tag,t.is_pause FROM tags t
			WHERE t.id=?2 AND t.deleted_at IS NULL AND `+ownedTag, id, t).Scan(&item.ID, &item.Name, &item.Paused))
	})

	return item, err
}

func (s CatalogStore) QuestionByAnswer(ctx context.Context, id learner.ID, a int64) (q int64, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		return missingCatalog(s.db.QueryRowContext(ctx, `SELECT q.id FROM questions q JOIN answers a ON a.question_id=q.id
			WHERE a.id=?2 AND a.deleted_at IS NULL AND q.deleted_at IS NULL AND `+ownedQuestion, id, a).Scan(&q))
	})

	return q, err
}

func (s CatalogStore) ChangeQuestion(ctx context.Context, id learner.ID, q int64, nextTag string, change func(*question.Aggregate, int64) error) error {
	return s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		item, err := loadQuestion(ctx, tx, id, q)
		if err != nil {
			return err
		}

		entity, err := question.Restore(item.State)
		if err != nil {
			return err
		}

		var tagID int64
		if nextTag != "" {
			tagID, _, err = resolveQuestionTag(ctx, tx, nextTag)
			if err != nil {
				return err
			}
		}

		if err = change(entity, tagID); err != nil {
			return err
		}

		next := entity.State()
		if _, err = tx.ExecContext(ctx, `UPDATE questions SET question=?2,tag_id=?3,
			deleted_at=CASE WHEN ?4 THEN CAST(unixepoch('subsec')*1000000 AS INTEGER) END,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1`,
			q, next.Text, next.TagID, next.Deleted); err != nil {
			return err
		}

		if next.Deleted {
			if _, err = tx.ExecContext(ctx, "UPDATE users_questions SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE question_id=?1 AND deleted_at IS NULL", q); err != nil {
				return err
			}
		}

		for i, answer := range next.Answers {
			if answer.Text == item.State.Answers[i].Text {
				continue
			}

			if _, err = tx.ExecContext(ctx, "UPDATE answers SET answer=?3,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE question_id=?1 AND id=?2", q, answer.ID, answer.Text); err != nil {
				return err
			}
		}

		return tx.Commit()
	})
}

func (s CatalogStore) ChangeTag(ctx context.Context, id learner.ID, t int64, change func(*tag.Topic) error) error {
	return s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		var state tag.TopicState

		err = tx.QueryRowContext(ctx, `SELECT t.id,t.tag,t.is_pause FROM tags t
			WHERE t.id=?2 AND t.deleted_at IS NULL AND `+ownedTag+``, id, t).Scan(&state.ID, &state.Name, &state.Paused)
		if err != nil {
			return missingCatalog(err)
		}

		topic, err := tag.RestoreTopic(state)
		if err != nil {
			return err
		}

		if err = change(topic); err != nil {
			return err
		}

		next := topic.State()
		if _, err = tx.ExecContext(ctx, "UPDATE tags SET tag=?2,is_pause=?3,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", t, next.Name, next.Paused); err != nil {
			return err
		}

		return tx.Commit()
	})
}

func (s CatalogStore) DeleteTagQuestions(ctx context.Context, id learner.ID, name string) error {
	return s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		_, err = tx.ExecContext(ctx, `UPDATE users_questions AS uq SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER)
			FROM questions q JOIN tags t ON t.id=q.tag_id
			WHERE uq.question_id=q.id AND uq.user_id=?1 AND uq.deleted_at IS NULL AND t.tag=?2`, id, name)
		if err != nil {
			return err
		}

		return tx.Commit()
	})
}

func missingCatalog(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrMissing
	}

	return err
}
