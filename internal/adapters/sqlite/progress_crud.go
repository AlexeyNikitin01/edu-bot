package sqlite

import (
	"context"
	"database/sql"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/ports"
)

func NewProgressCRUD(db transactions) sqlCRUD[progress.State, ports.ProgressCriteria, ports.ProgressOpts] {
	return sqlCRUD[progress.State, ports.ProgressCriteria, ports.ProgressOpts]{
		db: db, table: "users_questions",
		selectSQL: "SELECT e.id,e.user_id,e.question_id,e.total_correct,e.total_wrong,e.total_serial,e.time_repeat,e.is_edu,e.is_pause FROM users_questions e JOIN questions q ON q.id=e.question_id WHERE e.user_id=?1 AND (?2=0 OR e.id=?2) AND (?3=0 OR e.question_id=?3) AND e.deleted_at IS NULL AND q.deleted_at IS NULL",
		criteria: func(c ports.ProgressCriteria) sqlCriteria {
			return sqlCriteria{id: c.ID, extra: []any{c.QuestionID}, narrowed: c.ID != 0 || c.QuestionID != 0}
		},
		identity: func(e progress.State) int64 { return e.ID },
		scan: func(rows *sql.Rows) (progress.State, error) {
			var e progress.State

			err := rows.Scan(&e.ID, &e.LearnerID, &e.QuestionID, &e.Correct, &e.Wrong, &e.Series, &e.Next, &e.Active, &e.Paused)

			return e, err
		},
		insert: insertProgressRecord, replace: replaceProgressRecord,
		remove: func(ctx context.Context, tx *sql.Tx, _ learner.ID, e progress.State) error {
			_, err := tx.ExecContext(ctx, "UPDATE users_questions SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", e.ID)

			return err
		},
	}
}

func validProgress(e progress.State, owner learner.ID) bool {
	return e.LearnerID == owner && e.QuestionID > 0 && !e.Next.IsZero() && e.Correct >= 0 && e.Wrong >= 0 && e.Series >= 0 && !e.Deleted
}

func insertProgressRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, id int64, e progress.State, _ ports.ProgressOpts) (progress.State, error) {
	if !validProgress(e, owner) {
		return e, progress.ErrInvalidProgress
	}

	if _, err := loadQuestion(ctx, tx, owner, e.QuestionID); err != nil {
		return e, err
	}

	e.ID = id
	_, err := tx.ExecContext(ctx, "INSERT INTO users_questions(id,user_id,question_id,total_correct,total_wrong,total_serial,time_repeat,is_edu,is_pause) VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9)", e.ID, owner, e.QuestionID, e.Correct, e.Wrong, e.Series, e.Next, e.Active, e.Paused)

	return e, err
}

func replaceProgressRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, old, e progress.State, _ ports.ProgressOpts, _ bool) (progress.State, error) {
	if !validProgress(e, owner) || e.QuestionID != old.QuestionID {
		return e, progress.ErrInvalidProgress
	}

	e.ID = old.ID
	_, err := tx.ExecContext(ctx, "UPDATE users_questions SET total_correct=?2,total_wrong=?3,total_serial=?4,time_repeat=?5,is_edu=?6,is_pause=?7,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", e.ID, e.Correct, e.Wrong, e.Series, e.Next, e.Active, e.Paused)

	return e, err
}
