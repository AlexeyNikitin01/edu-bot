package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type learnerQueries interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Learners struct {
	db      learnerQueries
	observe func(context.Context, func(context.Context) error) error
}

func NewLearners(db learnerQueries, observe func(context.Context, func(context.Context) error) error) Learners {
	return Learners{db: db, observe: observe}
}

func (r Learners) Find(ctx context.Context, id learner.ID) (person learner.Learner, found bool, err error) {
	err = r.query(ctx, func(ctx context.Context) error {
		person, err = scanLearner(r.db.QueryRowContext(ctx,
			"SELECT tg_user_id, block FROM users WHERE tg_user_id = ?1 AND deleted_at IS NULL", id))

		found = err == nil
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})

	return person, found, err
}

func (r Learners) Register(ctx context.Context, data ports.Registration) (person learner.Learner, err error) {
	err = r.query(ctx, func(ctx context.Context) error {
		person, err = scanLearner(r.db.QueryRowContext(ctx, `
			INSERT INTO users (tg_user_id, chat_id, first_name) VALUES (?1, ?2, ?3)
			ON CONFLICT (tg_user_id) DO UPDATE SET
				chat_id = EXCLUDED.chat_id, first_name = EXCLUDED.first_name,
				deleted_at = NULL, updated_at = CAST(unixepoch('subsec')*1000000 AS INTEGER)
			WHERE users.deleted_at IS NOT NULL AND NOT users.block
			RETURNING tg_user_id, block
		`, data.ID, data.ChatID, data.Name))
		if errors.Is(err, sql.ErrNoRows) {
			person, err = scanLearner(r.db.QueryRowContext(ctx,
				"SELECT tg_user_id, block FROM users WHERE tg_user_id = ?1 AND (deleted_at IS NULL OR block)", data.ID))
		}

		return err
	})

	return person, err
}

func (r Learners) query(ctx context.Context, fn func(context.Context) error) error {
	if r.observe == nil {
		return fn(ctx)
	}

	return r.observe(ctx, fn)
}

func scanLearner(row *sql.Row) (learner.Learner, error) {
	var (
		id      learner.ID
		blocked bool
	)
	if err := row.Scan(&id, &blocked); err != nil {
		return learner.Learner{}, err
	}

	return learner.Restore(id, blocked)
}
