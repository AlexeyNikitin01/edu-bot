-- +goose Up
CREATE TABLE mcp_access_tokens (
    learner_id BIGINT PRIMARY KEY REFERENCES users (tg_user_id) ON DELETE CASCADE,
    token_digest BYTEA UNIQUE NOT NULL CHECK (octet_length(token_digest) = 32),
    expires_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE mcp_access_tokens;
