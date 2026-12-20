package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type MCPOAuth struct{ db mcpTokenQueries }

func NewMCPOAuth(db mcpTokenQueries) MCPOAuth { return MCPOAuth{db: db} }

func (s MCPOAuth) Begin(ctx context.Context, flow ports.MCPOAuthFlow) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO mcp_oauth_grants
		(flow_digest, browser_digest, client_id, resource, redirect_uri, state, pkce_challenge, expires_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, CAST(unixepoch('subsec')*1000000 AS INTEGER) + 600000000)`,
		flow.Flow[:], flow.Browser[:], flow.Client, flow.Resource, flow.Redirect, flow.State, flow.Challenge)

	return err
}

func (s MCPOAuth) Bind(ctx context.Context, flow, approval [sha256.Size]byte, id learner.ID) error {
	return requireOAuthRow(s.db.QueryRowContext(ctx, `UPDATE mcp_oauth_grants AS g
		SET learner_id=u.tg_user_id, approval_digest=?2
		FROM users u WHERE g.flow_digest=?1 AND g.learner_id IS NULL AND g.expires_at>CAST(unixepoch('subsec')*1000000 AS INTEGER)
		AND u.tg_user_id=?3 AND NOT u.block AND u.deleted_at IS NULL
		RETURNING 1`, flow[:], approval[:], id))
}

func (s MCPOAuth) Confirm(ctx context.Context, flow, browser, approval, code [sha256.Size]byte) (string, string, error) {
	var redirect, state string

	err := s.db.QueryRowContext(ctx, `UPDATE mcp_oauth_grants AS g
		SET browser_digest=NULL, approval_digest=NULL, code_digest=?4, expires_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) + 120000000
		FROM users u WHERE g.flow_digest=?1 AND g.browser_digest=?2 AND g.approval_digest=?3 AND g.expires_at>CAST(unixepoch('subsec')*1000000 AS INTEGER)
		AND u.tg_user_id=g.learner_id AND NOT u.block AND u.deleted_at IS NULL
		RETURNING redirect_uri, state`, flow[:], browser[:], approval[:], code[:]).Scan(&redirect, &state)

	return redirect, state, oauthGrantError(err)
}

func (s MCPOAuth) Exchange(ctx context.Context, code [sha256.Size]byte, flow ports.MCPOAuthFlow, tokens ports.MCPOAuthTokens) error {
	return requireOAuthRow(s.db.QueryRowContext(ctx, `UPDATE mcp_oauth_grants AS g
		SET code_digest=NULL, pkce_challenge='', state='', access_digest=?6, refresh_digest=?7,
		    expires_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) + 2592000000000, access_expires_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) + ?8 * 1000000
		FROM users u WHERE g.code_digest=?1 AND g.client_id=?2 AND g.resource=?3 AND g.redirect_uri=?4
		AND g.pkce_challenge=?5 AND g.expires_at>CAST(unixepoch('subsec')*1000000 AS INTEGER)
		AND u.tg_user_id=g.learner_id AND NOT u.block AND u.deleted_at IS NULL
		RETURNING 1`, code[:], flow.Client, flow.Resource, flow.Redirect, flow.Challenge, tokens.Access[:],
		tokens.Refresh[:], int(ports.MCPOAuthAccessTTL.Seconds())))
}

func (s MCPOAuth) Refresh(ctx context.Context, refresh [sha256.Size]byte, client, resource string, tokens ports.MCPOAuthTokens) error {
	return requireOAuthRow(s.db.QueryRowContext(ctx, `UPDATE mcp_oauth_grants AS g
		SET access_digest=?4, refresh_digest=?5,
		    expires_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) + 2592000000000, access_expires_at=CAST(unixepoch('subsec')*1000000 AS INTEGER) + ?6 * 1000000
		FROM users u WHERE g.refresh_digest=?1 AND g.client_id=?2 AND g.resource=?3 AND g.expires_at>CAST(unixepoch('subsec')*1000000 AS INTEGER)
		AND u.tg_user_id=g.learner_id AND NOT u.block AND u.deleted_at IS NULL
		RETURNING 1`, refresh[:], client, resource, tokens.Access[:], tokens.Refresh[:], int(ports.MCPOAuthAccessTTL.Seconds())))
}

func (s MCPOAuth) Authenticate(ctx context.Context, access [sha256.Size]byte, client, resource string) (learner.ID, error) {
	var id learner.ID

	err := s.db.QueryRowContext(ctx, `SELECT g.learner_id FROM mcp_oauth_grants g
		JOIN users u ON u.tg_user_id=g.learner_id
		WHERE g.access_digest=?1 AND g.client_id=?2 AND g.resource=?3 AND g.access_expires_at>CAST(unixepoch('subsec')*1000000 AS INTEGER)
		AND NOT u.block AND u.deleted_at IS NULL`, access[:], client, resource).Scan(&id)

	return id, oauthGrantError(err)
}

func (s MCPOAuth) PurgeExpired(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM mcp_oauth_grants WHERE expires_at <= CAST(unixepoch('subsec')*1000000 AS INTEGER)`)
	return err
}

func requireOAuthRow(row *sql.Row) error {
	var exists int
	return oauthGrantError(row.Scan(&exists))
}

func oauthGrantError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrMCPOAuthGrant
	}

	return err
}
