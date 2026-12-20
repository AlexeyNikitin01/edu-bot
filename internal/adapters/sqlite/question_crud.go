package sqlite

import (
	"context"
	"database/sql"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func NewQuestionCRUD(db transactions) questionCRUD {
	store := sqlCRUD[question.State, ports.QuestionCriteria, ports.QuestionOpts]{
		db: db, table: "questions",
		selectSQL: `SELECT e.id,e.tag_id,e.question,e.is_task FROM questions e
			WHERE e.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM tags t WHERE t.id=e.tag_id AND t.deleted_at IS NULL)
			AND (?2=0 OR e.id=?2) AND (?3=0 OR e.tag_id=?3)
			AND (?4=0 OR e.is_task=(?4=2)) AND (?5=0 OR e.id>?5)
			AND EXISTS (SELECT 1 FROM users_questions own WHERE own.question_id=e.id AND own.user_id=?1 AND own.deleted_at IS NULL)`,
		criteria: func(c ports.QuestionCriteria) sqlCriteria {
			return sqlCriteria{id: c.ID, extra: []any{c.TagID, int(c.Kind), c.AfterID}, narrowed: c.ID != 0 || c.TagID != 0}
		},
		listLimit: func(o ports.QuestionOpts) int { return o.Limit },
		identity:  func(e question.State) int64 { return e.ID },
		scan: func(rows *sql.Rows) (question.State, error) {
			var (
				e    question.State
				task bool
			)

			err := rows.Scan(&e.ID, &e.TagID, &e.Text, &task)

			e.Kind = question.Card
			if task {
				e.Kind = question.Task
			}

			return e, err
		},
		expand: expandQuestionCRUD, insert: insertQuestionRecord, replace: replaceQuestionRecord, remove: deleteQuestionRecord,
	}

	return questionCRUD{sqlCRUD: store}
}

func expandQuestionCRUD(ctx context.Context, tx *sql.Tx, e question.State) (question.State, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,question_id,answer,is_correct,deleted_at IS NOT NULL FROM answers WHERE question_id=?1 ORDER BY id", e.ID)
	if err != nil {
		return e, err
	}
	defer rows.Close()

	for rows.Next() {
		answer, err := scanAnswerCRUD(rows)
		if err != nil {
			return e, err
		}

		e.Answers = append(e.Answers, answer)
	}

	return e, rows.Err()
}

func requireQuestionTag(ctx context.Context, tx *sql.Tx, owner learner.ID, id int64) error {
	var target int64

	err := tx.QueryRowContext(ctx, "SELECT t.id FROM tags t WHERE t.id=?2 AND t.deleted_at IS NULL AND "+ownedTag, owner, id).Scan(&target)
	if err == sql.ErrNoRows {
		return ports.ErrCRUDNotFound
	}

	return err
}

func insertQuestionRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, id int64, e question.State, opts ports.QuestionOpts) (question.State, error) {
	if e.Deleted {
		return e, question.ErrInvalidQuestion
	}

	if err := question.ValidateTextLength(e.Text); err != nil {
		return e, err
	}

	if opts.NewTagName != "" {
		if e.TagID != 0 {
			return e, ports.ErrCRUDInvalid
		}

		tagID, created, err := resolveQuestionTag(ctx, tx, opts.NewTagName)
		if err != nil {
			return e, err
		}

		if !created {
			return e, ports.ErrCRUDConflict
		}

		e.TagID = tagID
	} else if err := requireQuestionTag(ctx, tx, owner, e.TagID); err != nil {
		return e, err
	}

	p, err := progress.Initial(owner, time.Now())
	if err != nil {
		return e, err
	}

	e.ID = id

	_, err = tx.ExecContext(ctx, "INSERT INTO questions(id,tag_id,question,is_task) VALUES (?1,?2,?3,?4)", id, e.TagID, e.Text, e.Kind == question.Task)
	if err != nil {
		return e, err
	}

	e, err = saveQuestionAnswers(ctx, tx, question.State{}, e)
	if err != nil {
		return e, err
	}

	_, err = tx.ExecContext(ctx, "INSERT INTO users_questions(question_id,user_id,time_repeat,is_edu) VALUES (?1,?2,?3,?4)", id, p.LearnerID, p.Next, p.Active)

	return e, err
}

func replaceQuestionRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, old, e question.State, opts ports.QuestionOpts, full bool) (question.State, error) {
	if e.Deleted {
		return e, question.ErrInvalidQuestion
	}

	shared, err := questionShared(ctx, tx, owner, old.ID)
	if err != nil {
		return e, err
	}

	if shared {
		return e, ports.ErrCRUDConflict
	}

	if opts.PatchFields != 0 {
		e = mergeQuestionPatch(old, e, opts.PatchFields)
	}

	if e.Text != old.Text {
		if err := question.ValidateTextLength(e.Text); err != nil {
			return e, err
		}
	}

	if e.TagID != old.TagID {
		if err := requireQuestionTag(ctx, tx, owner, e.TagID); err != nil {
			return e, err
		}
	}

	e.ID = old.ID
	if e.Answers == nil && !full {
		e.Answers = old.Answers
	}

	if opts.PatchFields != 0 && opts.PatchFields&ports.QuestionAnswers == 0 {
		_, err = question.Restore(e)
	} else {
		e, err = saveQuestionAnswers(ctx, tx, old, e)
	}

	if err != nil {
		return e, err
	}

	_, err = tx.ExecContext(ctx, "UPDATE questions SET tag_id=?2,question=?3,is_task=?4,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", e.ID, e.TagID, e.Text, e.Kind == question.Task)

	return e, err
}

func mergeQuestionPatch(current, patch question.State, fields ports.QuestionFields) question.State {
	if fields&ports.QuestionText != 0 {
		current.Text = patch.Text
	}

	if fields&ports.QuestionTag != 0 {
		current.TagID = patch.TagID
	}

	if fields&ports.QuestionAnswers != 0 {
		current.Answers = patch.Answers
	}

	return current
}

func saveQuestionAnswers(ctx context.Context, tx *sql.Tx, old, e question.State) (question.State, error) {
	prior := make(map[int64]question.Answer, len(old.Answers))
	for _, a := range old.Answers {
		prior[a.ID] = a
	}

	answers := make([]question.Answer, 0, len(e.Answers))
	for _, a := range e.Answers {
		previous, found := prior[a.ID]
		if a.QuestionID != 0 && a.QuestionID != e.ID || a.ID != 0 && (!found || previous.Deleted && !a.Deleted) {
			return e, question.ErrInvalidQuestion
		}

		a.QuestionID = e.ID
		if a.ID == 0 {
			var err error

			a.ID, err = allocateCRUDID(ctx, tx, "answers")
			if err != nil {
				return e, err
			}
		}

		answers = append(answers, a)
	}

	e.Answers = answers
	if _, err := question.Restore(e); err != nil {
		return e, err
	}

	for _, a := range e.Answers {
		if err := storeQuestionAnswer(ctx, tx, a, prior); err != nil {
			return e, err
		}

		delete(prior, a.ID)
	}

	for id := range prior {
		if _, err := tx.ExecContext(ctx, "UPDATE answers SET deleted_at=COALESCE(deleted_at,CAST(unixepoch('subsec')*1000000 AS INTEGER)),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", id); err != nil {
			return e, err
		}
	}

	return e, nil
}

func storeQuestionAnswer(ctx context.Context, tx *sql.Tx, a question.Answer, prior map[int64]question.Answer) error {
	if _, ok := prior[a.ID]; ok {
		_, err := tx.ExecContext(ctx, "UPDATE answers SET answer=?2,is_correct=?3,deleted_at=CASE WHEN ?4 THEN COALESCE(deleted_at,CAST(unixepoch('subsec')*1000000 AS INTEGER)) END,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", a.ID, a.Text, a.Correct, a.Deleted)

		return err
	}

	_, err := tx.ExecContext(ctx, "INSERT INTO answers(id,question_id,answer,is_correct,deleted_at) VALUES (?1,?2,?3,?4,CASE WHEN ?5 THEN CAST(unixepoch('subsec')*1000000 AS INTEGER) END)", a.ID, a.QuestionID, a.Text, a.Correct, a.Deleted)

	return err
}

func questionShared(ctx context.Context, tx *sql.Tx, owner learner.ID, id int64) (shared bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users_questions
		WHERE question_id=?1 AND user_id<>?2 AND deleted_at IS NULL)`, id, owner).Scan(&shared)

	return shared, err
}

func deleteQuestionRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, e question.State) error {
	shared, err := questionShared(ctx, tx, owner, e.ID)
	if err != nil {
		return err
	}

	if !shared {
		if _, err := tx.ExecContext(ctx, "UPDATE questions SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", e.ID); err != nil {
			return err
		}
	}

	_, err = tx.ExecContext(ctx, "UPDATE users_questions SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE question_id=?1 AND user_id=?2 AND deleted_at IS NULL", e.ID, owner)

	return err
}
