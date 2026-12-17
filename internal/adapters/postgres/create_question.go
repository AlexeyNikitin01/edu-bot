package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

type transactions interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type QuestionWriter struct {
	db      transactions
	observe func(context.Context, func(context.Context) error) error
}

func NewQuestionWriter(db transactions, observe func(context.Context, func(context.Context) error) error) QuestionWriter {
	return QuestionWriter{db: db, observe: observe}
}

func (w QuestionWriter) Create(ctx context.Context, tag string, build func(int64) (question.State, progress.State, error)) error {
	call := func(ctx context.Context) error {
		return withCRUDTransaction(ctx, w.db, nil, func(tx *sql.Tx) error {
			tagID, _, err := resolveQuestionTag(ctx, tx, tag)
			if err != nil {
				return err
			}

			q, p, err := build(tagID)
			if err != nil {
				return err
			}

			return insertQuestion(ctx, tx, q, p)
		})
	}
	if w.observe == nil {
		return call(ctx)
	}

	return w.observe(ctx, call)
}

func resolveQuestionTag(ctx context.Context, tx *sql.Tx, name string) (int64, bool, error) {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", name); err != nil {
		return 0, false, err
	}

	var (
		id         int64
		duplicates int
	)

	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(min(id), 0), count(*)
		FROM (SELECT id FROM tags WHERE tag = $1 AND deleted_at IS NULL LIMIT 2) found
	`, name).Scan(&id, &duplicates)
	if err != nil {
		return 0, false, err
	}

	switch duplicates {
	case 0:
		err = tx.QueryRowContext(ctx, "INSERT INTO tags (tag) VALUES ($1) RETURNING id", name).Scan(&id)
	case 2:
		err = fmt.Errorf("название тега неоднозначно: %w", ports.ErrCRUDAmbiguous)
	}

	return id, duplicates == 0 && err == nil, err
}

func insertQuestion(ctx context.Context, tx *sql.Tx, entity question.State, state progress.State) error {
	if err := question.ValidateTextLength(entity.Text); err != nil {
		return err
	}
	var id int64

	err := tx.QueryRowContext(ctx, `
		INSERT INTO questions (question, tag_id, is_task) VALUES ($1,$2,$3) RETURNING id
	`, entity.Text, entity.TagID, entity.Kind == question.Task).Scan(&id)
	if err != nil {
		return err
	}

	for _, answer := range entity.Answers {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO answers (question_id, answer, is_correct) VALUES ($1,$2,$3)
		`, id, answer.Text, answer.Correct); err != nil {
			return err
		}
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO users_questions (question_id, user_id, time_repeat, total_correct, total_wrong, total_serial, is_edu, is_pause)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
	`, id, state.LearnerID, state.Next, state.Correct, state.Wrong, state.Series, state.Active, state.Paused)

	return err
}
