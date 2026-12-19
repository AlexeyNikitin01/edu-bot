package sqlite

import (
	"context"
	"database/sql"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

func NewLearnerCRUD(db transactions) ports.LearnerCRUD {
	return sqlCRUD[ports.LearnerRecord, ports.LearnerCriteria, ports.LearnerOpts]{
		db: db, table: "users",
		selectSQL: "SELECT e.tg_user_id,e.chat_id,e.first_name,e.block FROM users e WHERE e.tg_user_id=?1 AND (?2=0 OR e.tg_user_id=?2) AND e.deleted_at IS NULL",
		criteria:  func(c ports.LearnerCriteria) sqlCriteria { return sqlCriteria{id: int64(c.ID), narrowed: c.ID != 0} },
		identity:  learnerRecordID,
		scan: func(rows *sql.Rows) (ports.LearnerRecord, error) {
			var (
				record  ports.LearnerRecord
				blocked bool
			)
			if err := rows.Scan(&record.Registration.ID, &record.Registration.ChatID, &record.Registration.Name, &blocked); err != nil {
				return record, err
			}

			var err error

			record.Learner, err = learner.Restore(record.Registration.ID, blocked)

			return record, err
		},
		insert: insertLearnerRecord, replace: replaceLearnerRecord,
		remove: func(ctx context.Context, tx *sql.Tx, _ learner.ID, e ports.LearnerRecord) error {
			_, err := tx.ExecContext(ctx, "UPDATE users SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE tg_user_id=?1", learnerRecordID(e))

			return err
		},
	}
}

func learnerRecordID(e ports.LearnerRecord) int64 {
	if e.Registration.ID != 0 {
		return int64(e.Registration.ID)
	}

	return int64(e.Learner.ID())
}

func validateLearnerRecord(owner learner.ID, e ports.LearnerRecord) error {
	if learnerRecordID(e) != int64(owner) || e.Learner.ID() != 0 && e.Learner.ID() != owner || e.Registration.ChatID == 0 {
		return ports.ErrCRUDInvalid
	}

	return nil
}

func insertLearnerRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, _ int64, e ports.LearnerRecord, _ ports.LearnerOpts) (ports.LearnerRecord, error) {
	if err := validateLearnerRecord(owner, e); err != nil {
		return e, err
	}

	e.Registration.ID = owner

	_, err := tx.ExecContext(ctx, "INSERT INTO users (tg_user_id,chat_id,first_name,block) VALUES (?1,?2,?3,?4)", owner, e.Registration.ChatID, e.Registration.Name, e.Learner.Blocked())
	if err != nil {
		return e, err
	}

	e.Learner, err = learner.Restore(owner, e.Learner.Blocked())

	return e, err
}

func replaceLearnerRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, old, e ports.LearnerRecord, _ ports.LearnerOpts, _ bool) (ports.LearnerRecord, error) {
	if learnerRecordID(e) == 0 {
		e.Registration.ID = owner
	}

	if err := validateLearnerRecord(owner, e); err != nil {
		return e, err
	}

	e.Registration.ID = owner
	e.Learner = old.Learner
	_, err := tx.ExecContext(ctx, "UPDATE users SET chat_id=?2,first_name=?3,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE tg_user_id=?1", owner, e.Registration.ChatID, e.Registration.Name)

	return e, err
}
