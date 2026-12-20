-- +goose Up
CREATE TABLE study_reminders (
    learner_id BIGINT PRIMARY KEY REFERENCES users (tg_user_id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT true,
    retry_count INTEGER NOT NULL DEFAULT 0,
    previous_days INTEGER NOT NULL DEFAULT 1,
    interval_days INTEGER NOT NULL DEFAULT 2,
    next_on DATE,
    lease_until TIMESTAMPTZ
);
CREATE INDEX study_reminders_due ON study_reminders (next_on) WHERE enabled AND next_on IS NOT NULL;

INSERT INTO study_reminders (learner_id, next_on)
SELECT DISTINCT user_id, (now() AT TIME ZONE 'UTC')::date + 2
FROM users_questions WHERE deleted_at IS NULL;

-- +goose StatementBegin
CREATE FUNCTION schedule_study_reminder() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO study_reminders (learner_id, next_on) VALUES (NEW.user_id, (now() AT TIME ZONE 'UTC')::date + 2)
        ON CONFLICT (learner_id) DO UPDATE SET next_on=EXCLUDED.next_on
        WHERE study_reminders.next_on IS NULL AND study_reminders.retry_count=0;
    ELSIF NEW.total_correct > OLD.total_correct OR NEW.total_wrong > OLD.total_wrong THEN
        INSERT INTO study_reminders (learner_id, next_on) VALUES (NEW.user_id, (now() AT TIME ZONE 'UTC')::date + 2)
        ON CONFLICT (learner_id) DO UPDATE SET retry_count=0, previous_days=1, interval_days=2,
            next_on=EXCLUDED.next_on, lease_until=NULL;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER schedule_study_reminder
AFTER INSERT OR UPDATE OF total_correct, total_wrong ON users_questions
FOR EACH ROW EXECUTE FUNCTION schedule_study_reminder();

-- +goose Down
DROP TRIGGER schedule_study_reminder ON users_questions;
DROP FUNCTION schedule_study_reminder();
DROP TABLE study_reminders;
