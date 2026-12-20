-- +goose Up
CREATE TABLE dialog_drafts (
    learner_id INTEGER PRIMARY KEY,
    payload BLOB NOT NULL,
    expires_at TIMESTAMP NOT NULL
);
CREATE INDEX dialog_drafts_expiry ON dialog_drafts (expires_at);

CREATE TABLE review_reservations (
    learner_id INTEGER PRIMARY KEY,
    owner TEXT NOT NULL,
    question_id INTEGER NOT NULL,
    expires_at TIMESTAMP NOT NULL
);
CREATE INDEX review_reservations_expiry ON review_reservations (expires_at);
