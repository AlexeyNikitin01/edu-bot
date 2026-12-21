package postgres

import (
	"context"

	"bot/internal/domain/learner"
)

const accessibleAudioTag = ` FROM tags t WHERE t.id=$2 AND t.deleted_at IS NULL AND ` + ownedTag

func (s CatalogStore) TagAudio(ctx context.Context, id learner.ID, tagID int64) (enabled bool, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		return missingCatalog(s.db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM learner_tag_audio WHERE learner_id=$1 AND tag_id=t.id)`+accessibleAudioTag,
			id, tagID).Scan(&enabled))
	})

	return enabled, err
}

func (s CatalogStore) SetTagAudio(ctx context.Context, id learner.ID, tagID int64, enabled bool) error {
	return s.run(ctx, func(ctx context.Context) error {
		statement := `DELETE FROM learner_tag_audio a USING allowed
			WHERE a.learner_id=$1 AND a.tag_id=allowed.id`
		if enabled {
			statement = `INSERT INTO learner_tag_audio (learner_id, tag_id)
				SELECT $1, id FROM allowed ON CONFLICT DO NOTHING`
		}

		var accessibleID int64

		return missingCatalog(s.db.QueryRowContext(ctx,
			`WITH allowed AS (SELECT t.id`+accessibleAudioTag+`), changed AS (`+statement+`)
			SELECT id FROM allowed`, id, tagID).Scan(&accessibleID))
	})
}
