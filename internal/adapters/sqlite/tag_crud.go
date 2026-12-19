package sqlite

import (
	"context"
	"database/sql"

	"bot/internal/domain/learner"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

func NewTagCRUD(db transactions) sqlCRUD[tag.TopicState, ports.TagCriteria, ports.TagOpts] {
	return sqlCRUD[tag.TopicState, ports.TagCriteria, ports.TagOpts]{
		db: db, table: "tags",
		selectSQL: "SELECT e.id,e.tag,e.is_pause FROM tags e WHERE e.deleted_at IS NULL AND (?2=0 OR e.id=?2) AND (?3='' OR e.tag=?3) AND EXISTS (SELECT 1 FROM questions q JOIN users_questions u ON u.question_id=q.id WHERE q.tag_id=e.id AND q.deleted_at IS NULL AND u.user_id=?1 AND u.deleted_at IS NULL)",
		criteria: func(c ports.TagCriteria) sqlCriteria {
			return sqlCriteria{id: c.ID, extra: []any{c.Name}, narrowed: c.ID != 0 || c.Name != ""}
		},
		identity: func(e tag.TopicState) int64 { return e.ID },
		scan: func(rows *sql.Rows) (tag.TopicState, error) {
			var e tag.TopicState

			err := rows.Scan(&e.ID, &e.Name, &e.Paused)

			return e, err
		},
		insert: insertTagRecord, replace: replaceTagRecord,
		remove: func(ctx context.Context, tx *sql.Tx, owner learner.ID, e tag.TopicState) error {
			_, err := tx.ExecContext(ctx, `UPDATE users_questions AS u SET deleted_at=CAST(unixepoch('subsec')*1000000 AS INTEGER),updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER)
				FROM questions q WHERE u.question_id=q.id AND q.tag_id=?2 AND u.user_id=?1 AND u.deleted_at IS NULL`, owner, e.ID)

			return err
		},
	}
}

func insertTagRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, id int64, e tag.TopicState, o ports.TagOpts) (tag.TopicState, error) {
	if o.AttachQuestionID <= 0 || o.TogglePaused || e.Deleted {
		return e, ports.ErrCRUDInvalid
	}

	entity, err := tag.NewTopic(e.Name)
	if err != nil {
		return e, err
	}

	if err = entity.SetPaused(e.Paused); err != nil {
		return e, err
	}

	if _, err = loadQuestion(ctx, tx, owner, o.AttachQuestionID); err != nil {
		return e, err
	}

	e = entity.State()

	e.ID = id
	if _, err = tx.ExecContext(ctx, "INSERT INTO tags(id,tag,is_pause) VALUES (?1,?2,?3)", id, e.Name, e.Paused); err != nil {
		return e, err
	}

	_, err = tx.ExecContext(ctx, "UPDATE questions SET tag_id=?2,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE id=?1", o.AttachQuestionID, id)

	return e, err
}

func replaceTagRecord(ctx context.Context, tx *sql.Tx, owner learner.ID, old, e tag.TopicState, o ports.TagOpts, full bool) (tag.TopicState, error) {
	if e.Deleted || o.AttachQuestionID != 0 || full && o.TogglePaused {
		return e, ports.ErrCRUDInvalid
	}

	entity, err := tag.RestoreTopic(old)
	if err != nil {
		return e, err
	}

	if o.TogglePaused {
		err = entity.SetPaused(!old.Paused)
	} else {
		err = entity.Rename(e.Name)
		if err == nil {
			err = entity.SetPaused(e.Paused)
		}
	}

	if err != nil {
		return e, err
	}

	e = entity.State()

	result, err := tx.ExecContext(ctx, "UPDATE tags AS t SET tag=?3,is_pause=?4,updated_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) WHERE t.id=?2 AND t.deleted_at IS NULL AND "+ownedTag, owner, e.ID, e.Name, e.Paused)
	if err != nil {
		return e, err
	}

	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return e, ports.ErrCRUDNotFound
	}

	return e, err
}
