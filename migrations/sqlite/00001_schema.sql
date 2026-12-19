-- +goose Up
CREATE TABLE users (
    tg_user_id INTEGER PRIMARY KEY,
    chat_id INTEGER NOT NULL UNIQUE,
    first_name TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    updated_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    deleted_at TIMESTAMP,
    block BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE tags (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tag TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    updated_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    deleted_at TIMESTAMP,
    is_pause BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE questions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    question TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    updated_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    deleted_at TIMESTAMP,
    tag_id INTEGER NOT NULL REFERENCES tags (id),
    is_task BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE answers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    question_id INTEGER NOT NULL REFERENCES questions (id) ON DELETE CASCADE ON UPDATE CASCADE,
    answer TEXT NOT NULL DEFAULT '',
    is_correct BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    updated_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    deleted_at TIMESTAMP
);

CREATE TABLE users_questions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    question_id INTEGER NOT NULL REFERENCES questions (id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users (tg_user_id) ON DELETE CASCADE ON UPDATE CASCADE,
    total_correct INTEGER NOT NULL DEFAULT 0,
    total_wrong INTEGER NOT NULL DEFAULT 0,
    is_edu BOOLEAN NOT NULL DEFAULT true,
    poll_id TEXT UNIQUE,
    time_repeat TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    total_serial INTEGER NOT NULL DEFAULT 0,
    correct_answer INTEGER,
    is_pause BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    updated_at TIMESTAMP NOT NULL DEFAULT (CAST(unixepoch('subsec')*1000000 AS INTEGER)),
    deleted_at TIMESTAMP,
    total_shown INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX tags_name ON tags (tag) WHERE deleted_at IS NULL;
CREATE INDEX questions_tag ON questions (tag_id);
CREATE INDEX answers_question ON answers (question_id);
CREATE INDEX users_questions_owner ON users_questions (user_id, question_id) WHERE deleted_at IS NULL;
CREATE INDEX users_questions_due ON users_questions (time_repeat) WHERE deleted_at IS NULL AND is_edu AND NOT is_pause;

CREATE TABLE mcp_card_keys (
    learner_id INTEGER NOT NULL REFERENCES users (tg_user_id) ON DELETE CASCADE,
    client_key TEXT NOT NULL,
    question_id INTEGER NOT NULL REFERENCES questions (id) ON DELETE CASCADE,
    PRIMARY KEY (learner_id, client_key),
    UNIQUE (learner_id, question_id)
);
CREATE INDEX mcp_card_keys_question_id ON mcp_card_keys (question_id);

CREATE TABLE mcp_access_tokens (
    learner_id INTEGER PRIMARY KEY REFERENCES users (tg_user_id) ON DELETE CASCADE,
    token_digest BLOB UNIQUE NOT NULL CHECK (length(token_digest) = 32),
    expires_at TIMESTAMP NOT NULL
);

CREATE TABLE mcp_oauth_grants (
    flow_digest BLOB NOT NULL PRIMARY KEY,
    browser_digest BLOB,
    approval_digest BLOB,
    code_digest BLOB UNIQUE,
    access_digest BLOB UNIQUE,
    refresh_digest BLOB UNIQUE,
    learner_id INTEGER REFERENCES users (tg_user_id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    resource TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    state TEXT NOT NULL,
    pkce_challenge TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    access_expires_at TIMESTAMP
);
CREATE INDEX mcp_oauth_grants_learner ON mcp_oauth_grants (learner_id);
CREATE INDEX mcp_oauth_grants_expiry ON mcp_oauth_grants (expires_at);

CREATE TABLE study_reminders (
    learner_id INTEGER PRIMARY KEY REFERENCES users (tg_user_id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT true,
    retry_count INTEGER NOT NULL DEFAULT 0,
    previous_days INTEGER NOT NULL DEFAULT 1,
    interval_days INTEGER NOT NULL DEFAULT 2,
    next_on TEXT,
    lease_until TIMESTAMP
);
CREATE INDEX study_reminders_due ON study_reminders (next_on) WHERE enabled AND next_on IS NOT NULL;

-- +goose StatementBegin
CREATE TRIGGER schedule_new_study_reminder AFTER INSERT ON users_questions
BEGIN
    INSERT INTO study_reminders (learner_id, next_on) VALUES (NEW.user_id, date('now', '+2 days'))
    ON CONFLICT (learner_id) DO UPDATE SET next_on=excluded.next_on
    WHERE study_reminders.next_on IS NULL AND study_reminders.retry_count=0;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER reschedule_study_reminder AFTER UPDATE OF total_correct, total_wrong ON users_questions
WHEN NEW.total_correct > OLD.total_correct OR NEW.total_wrong > OLD.total_wrong
BEGIN
    INSERT INTO study_reminders (learner_id, next_on) VALUES (NEW.user_id, date('now', '+2 days'))
    ON CONFLICT (learner_id) DO UPDATE SET retry_count=0, previous_days=1, interval_days=2,
        next_on=excluded.next_on, lease_until=NULL;
END;
-- +goose StatementEnd
