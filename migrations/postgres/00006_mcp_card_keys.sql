-- +goose Up
CREATE TABLE mcp_card_keys (
    learner_id BIGINT NOT NULL REFERENCES users (tg_user_id) ON DELETE CASCADE,
    client_key UUID NOT NULL,
    question_id BIGINT NOT NULL REFERENCES questions (id) ON DELETE CASCADE,
    PRIMARY KEY (learner_id, client_key),
    UNIQUE (learner_id, question_id)
);

CREATE INDEX mcp_card_keys_question_id ON mcp_card_keys (question_id);

-- +goose Down
DROP TABLE mcp_card_keys;
