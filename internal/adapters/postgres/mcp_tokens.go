package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
)

type mcpTokenQueries interface {
	learnerQueries
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type MCPTokens struct{ db mcpTokenQueries }

func NewMCPTokens(db mcpTokenQueries) MCPTokens {
	return MCPTokens{db: db}
}

func (s MCPTokens) Save(ctx context.Context, id learner.ID, digest [sha256.Size]byte, expires time.Time) error {
	err := s.db.QueryRowContext(ctx, `INSERT INTO mcp_access_tokens (learner_id, token_digest, expires_at)
		SELECT tg_user_id, $2, $3 FROM users WHERE tg_user_id=$1 AND NOT block AND deleted_at IS NULL
		ON CONFLICT (learner_id) DO UPDATE SET token_digest=EXCLUDED.token_digest, expires_at=EXCLUDED.expires_at
		RETURNING learner_id`, id, digest[:], expires).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ErrMCPUnauthorized
	}

	return err
}

func (s MCPTokens) Find(ctx context.Context, digest [sha256.Size]byte, now time.Time) (learner.ID, error) {
	var id learner.ID

	err := s.db.QueryRowContext(ctx, `SELECT t.learner_id FROM mcp_access_tokens t JOIN users u ON u.tg_user_id=t.learner_id
		WHERE t.token_digest=$1 AND t.expires_at>$2 AND NOT u.block AND u.deleted_at IS NULL`, digest[:], now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, catalog.ErrMCPUnauthorized
	}

	return id, err
}

func (s MCPTokens) Revoke(ctx context.Context, id learner.ID) error {
	_, err := s.db.ExecContext(ctx, `WITH revoked_keys AS (DELETE FROM mcp_access_tokens WHERE learner_id=$1)
		DELETE FROM mcp_oauth_grants WHERE learner_id=$1`, id)

	return err
}
