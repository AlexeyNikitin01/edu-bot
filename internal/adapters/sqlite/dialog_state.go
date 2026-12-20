package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type Drafts struct {
	db  *sql.DB
	ttl time.Duration
}

func NewDrafts(db *sql.DB, ttl time.Duration) Drafts {
	return Drafts{db: db, ttl: ttl}
}

func (d Drafts) Get(ctx context.Context, id learner.ID) (ports.Draft, bool, error) {
	var draft ports.Draft
	var payload []byte
	err := d.db.QueryRowContext(ctx, `SELECT payload FROM dialog_drafts
		WHERE learner_id=?1 AND expires_at>?2`, id, time.Now()).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return draft, false, nil
	}
	if err != nil {
		return draft, false, err
	}
	err = json.Unmarshal(payload, &draft)
	return draft, err == nil, err
}

func (d Drafts) Put(ctx context.Context, id learner.ID, draft ports.Draft) error {
	payload, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	return withCRUDTransaction(ctx, d.db, nil, func(tx *sql.Tx) error {
		now := time.Now()
		if _, err := tx.ExecContext(ctx, "DELETE FROM dialog_drafts WHERE expires_at<=?1", now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO dialog_drafts (learner_id, payload, expires_at) VALUES (?1,?2,?3)
			ON CONFLICT (learner_id) DO UPDATE SET payload=excluded.payload, expires_at=excluded.expires_at`,
			id, payload, now.Add(d.ttl))
		return err
	})
}

func (d Drafts) Delete(ctx context.Context, id learner.ID) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM dialog_drafts WHERE learner_id=?1", id)
	return err
}

type Reservations struct {
	db  *sql.DB
	ttl time.Duration
}

func NewReservations(db *sql.DB, ttl time.Duration) Reservations {
	return Reservations{db: db, ttl: ttl}
}

const activeReservation = `SELECT owner, question_id FROM review_reservations WHERE learner_id=?1 AND expires_at>?2`

func readReservation(row *sql.Row) (ports.Claim, error) {
	var claim ports.Claim
	err := row.Scan(&claim.Owner, &claim.QuestionID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return claim, err
}

func (r Reservations) Current(ctx context.Context, id learner.ID) (ports.Claim, error) {
	return readReservation(r.db.QueryRowContext(ctx, activeReservation, id, time.Now()))
}

func (r Reservations) Replace(ctx context.Context, id learner.ID, current, next ports.Claim) (bool, error) {
	won := false
	err := withCRUDTransaction(ctx, r.db, nil, func(tx *sql.Tx) error {
		now := time.Now()
		active, err := readReservation(tx.QueryRowContext(ctx, activeReservation, id, now))
		if err != nil || active != current {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM review_reservations WHERE expires_at<=?1", now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO review_reservations (learner_id, owner, question_id, expires_at)
			VALUES (?1,?2,?3,?4)
			ON CONFLICT (learner_id) DO UPDATE SET owner=excluded.owner,
				question_id=excluded.question_id, expires_at=excluded.expires_at`,
			id, next.Owner, next.QuestionID, now.Add(r.ttl))
		won = err == nil
		return err
	})
	return won && err == nil, err
}

func (r Reservations) Release(ctx context.Context, id learner.ID, claim ports.Claim) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM review_reservations
		WHERE learner_id=?1 AND owner=?2 AND question_id=?3`, id, claim.Owner, claim.QuestionID)
	return err
}
