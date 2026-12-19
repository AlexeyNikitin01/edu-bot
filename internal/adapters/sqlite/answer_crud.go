package sqlite

import (
	"context"
	"database/sql"

	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func NewAnswerCRUD(db transactions) sqlCRUD[question.Answer, ports.AnswerCriteria, ports.AnswerOpts] {
	return sqlCRUD[question.Answer, ports.AnswerCriteria, ports.AnswerOpts]{
		db: db, table: "answers",
		selectSQL: "SELECT e.id,e.question_id,e.answer,e.is_correct,false FROM answers e JOIN questions q ON q.id=e.question_id JOIN tags t ON t.id=q.tag_id WHERE e.deleted_at IS NULL AND q.deleted_at IS NULL AND t.deleted_at IS NULL AND (?2=0 OR e.id=?2) AND (?3=0 OR e.question_id=?3) AND " + ownedQuestion,
		criteria: func(c ports.AnswerCriteria) sqlCriteria {
			return sqlCriteria{id: c.ID, extra: []any{c.QuestionID}, narrowed: c.ID != 0 || c.QuestionID != 0}
		},
		identity: func(e question.Answer) int64 { return e.ID },
		group:    func(e question.Answer) int64 { return e.QuestionID },
		scan:     scanAnswerCRUD, insert: insertAnswerRecord, replace: replaceAnswerRecord, validate: validateAnswerAggregate,
		remove: func(ctx context.Context, tx *sql.Tx, _ learner.ID, e question.Answer) error {
			_, err := tx.ExecContext(ctx, "UPDATE answers SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", e.ID)

			return err
		},
	}
}

func scanAnswerCRUD(rows *sql.Rows) (question.Answer, error) {
	var e question.Answer

	err := rows.Scan(&e.ID, &e.QuestionID, &e.Text, &e.Correct, &e.Deleted)

	return e, err
}

func insertAnswerRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, id int64, e question.Answer, _ ports.AnswerOpts) (question.Answer, error) {
	if e.QuestionID <= 0 || e.Deleted {
		return e, question.ErrInvalidQuestion
	}

	if _, err := loadQuestion(ctx, tx, owner, e.QuestionID); err != nil {
		return e, err
	}

	e.ID = id
	err := storeQuestionAnswer(ctx, tx, e, nil)

	return e, err
}

func replaceAnswerRecord(ctx context.Context, tx *sql.Tx, _ learner.ID, old, e question.Answer, _ ports.AnswerOpts, _ bool) (question.Answer, error) {
	if e.QuestionID != 0 && e.QuestionID != old.QuestionID || e.Deleted {
		return e, question.ErrInvalidQuestion
	}

	e.ID, e.QuestionID = old.ID, old.QuestionID
	_, err := tx.ExecContext(ctx, "UPDATE answers SET answer=?2,is_correct=?3,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", old.ID, e.Text, e.Correct)

	return e, err
}

func validateAnswerAggregate(ctx context.Context, tx *sql.Tx, owner learner.ID, e question.Answer) error {
	item, err := loadQuestion(ctx, tx, owner, e.QuestionID)
	if err != nil {
		return err
	}

	_, err = question.Restore(item.State)

	return err
}
