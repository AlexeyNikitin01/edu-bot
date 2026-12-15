package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"bot/internal/application/catalog"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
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
		tx, err := w.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		tagID, err := resolveQuestionTag(ctx, tx, tag)
		if err != nil {
			return err
		}
		q, p, err := build(tagID)
		if err != nil {
			return err
		}
		if err = insertQuestion(ctx, tx, q, p); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return fmt.Errorf("%w: %w", catalog.ErrSaveUnknown, err)
		}
		return nil
	}
	if w.observe == nil {
		return call(ctx)
	}
	return w.observe(ctx, call)
}

func resolveQuestionTag(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", name); err != nil {
		return 0, err
	}
	var id int64
	var duplicates int
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(min(id), 0), count(*)
		FROM (SELECT id FROM tags WHERE tag = $1 AND deleted_at IS NULL LIMIT 2) found
	`, name).Scan(&id, &duplicates)
	if err != nil {
		return 0, err
	}
	switch duplicates {
	case 0:
		err = tx.QueryRowContext(ctx, "INSERT INTO tags (tag) VALUES ($1) RETURNING id", name).Scan(&id)
	case 2:
		err = errors.New("название тега неоднозначно")
	}
	return id, err
}

func insertQuestion(ctx context.Context, tx *sql.Tx, entity question.State, state progress.State) error {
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
