-- +goose Up
CREATE TABLE mcp_oauth_grants (
    flow_digest BYTEA PRIMARY KEY,
    browser_digest BYTEA,
    approval_digest BYTEA,
    code_digest BYTEA UNIQUE,
    access_digest BYTEA UNIQUE,
    refresh_digest BYTEA UNIQUE,
    learner_id BIGINT REFERENCES users (tg_user_id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    resource TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    state TEXT NOT NULL,
    pkce_challenge TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    access_expires_at TIMESTAMPTZ
);
CREATE INDEX mcp_oauth_grants_learner ON mcp_oauth_grants (learner_id);
CREATE INDEX mcp_oauth_grants_expiry ON mcp_oauth_grants (expires_at);

-- +goose Down
DROP TABLE mcp_oauth_grants;
