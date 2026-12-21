-- +goose Up
CREATE TABLE learner_tag_audio (
    learner_id INTEGER NOT NULL REFERENCES users (tg_user_id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (learner_id, tag_id)
);

-- +goose Down
DROP TABLE learner_tag_audio;
