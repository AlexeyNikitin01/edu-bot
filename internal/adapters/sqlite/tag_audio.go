package sqlite

import (
	"context"

	"bot/internal/domain/learner"
)

const accessibleAudioTag = ` FROM tags t WHERE t.id=?2 AND t.deleted_at IS NULL AND ` + ownedTag

func (s CatalogStore) TagAudio(ctx context.Context, id learner.ID, tagID int64) (enabled bool, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		return missingCatalog(s.db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM learner_tag_audio WHERE learner_id=?1 AND tag_id=t.id)`+accessibleAudioTag,
			id, tagID).Scan(&enabled))
	})

	return enabled, err
}

func (s CatalogStore) SetTagAudio(ctx context.Context, id learner.ID, tagID int64, enabled bool) error {
	return s.run(ctx, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		var accessibleID int64
		if err = missingCatalog(tx.QueryRowContext(ctx, `SELECT t.id`+accessibleAudioTag, id, tagID).Scan(&accessibleID)); err != nil {
			return err
		}

		statement := `DELETE FROM learner_tag_audio WHERE learner_id=?1 AND tag_id=?2`
		if enabled {
			statement = `INSERT INTO learner_tag_audio (learner_id, tag_id) VALUES (?1, ?2) ON CONFLICT DO NOTHING`
		}

		if _, err = tx.ExecContext(ctx, statement, id, accessibleID); err != nil {
			return err
		}

		return tx.Commit()
	})
}
