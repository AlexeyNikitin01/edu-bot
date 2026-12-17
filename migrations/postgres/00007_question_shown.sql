-- +goose Up
ALTER TABLE users_questions ADD COLUMN total_shown BIGINT NOT NULL DEFAULT 0;
UPDATE users_questions SET total_shown = total_correct + total_wrong;

-- +goose Down
ALTER TABLE users_questions DROP COLUMN total_shown;
