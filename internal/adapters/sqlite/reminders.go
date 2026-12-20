package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type reminderQueries interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type StudyReminders struct{ db reminderQueries }

func NewStudyReminders(db reminderQueries) StudyReminders { return StudyReminders{db: db} }

func (s StudyReminders) Enabled(ctx context.Context, id learner.ID) (bool, error) {
	var enabled bool

	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(
		(SELECT enabled FROM study_reminders WHERE learner_id = ?1), true)`, id).Scan(&enabled)

	return enabled, err
}

func (s StudyReminders) SetEnabled(ctx context.Context, id learner.ID, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO study_reminders (learner_id, enabled, next_on)
		VALUES (?1, ?2, CASE WHEN EXISTS (SELECT 1 FROM users_questions WHERE user_id=?1 AND deleted_at IS NULL)
		    THEN date('now', '+2 days') END)
		ON CONFLICT (learner_id) DO UPDATE SET enabled=EXCLUDED.enabled,
		    retry_count=0, previous_days=1, interval_days=2, next_on=EXCLUDED.next_on, lease_until=NULL
		WHERE study_reminders.enabled IS DISTINCT FROM EXCLUDED.enabled
		   OR (EXCLUDED.enabled AND study_reminders.next_on IS NULL)`, id, enabled)

	return err
}

func (s StudyReminders) Claim(ctx context.Context) (ports.StudyReminder, bool, error) {
	var reminder ports.StudyReminder

	err := s.db.QueryRowContext(ctx, `WITH candidate AS (
		SELECT r.learner_id, u.chat_id
		FROM study_reminders r JOIN users u ON u.tg_user_id=r.learner_id
		WHERE r.enabled AND r.next_on<=date('now') AND (r.lease_until IS NULL OR r.lease_until<=CAST(unixepoch('subsec')*1000000 AS INTEGER))
		    AND NOT u.block AND u.deleted_at IS NULL AND u.chat_id=u.tg_user_id AND u.chat_id>0
		    AND EXISTS (
		        SELECT 1 FROM users_questions uq
		        JOIN questions q ON q.id=uq.question_id
		        JOIN tags t ON t.id=q.tag_id
		        WHERE uq.user_id=r.learner_id AND uq.deleted_at IS NULL AND uq.is_edu AND NOT uq.is_pause
		            AND q.deleted_at IS NULL AND t.deleted_at IS NULL AND NOT t.is_pause
		    )
		ORDER BY r.next_on, r.learner_id LIMIT 1
	)
	UPDATE study_reminders AS r SET lease_until=CAST(unixepoch('subsec')*1000000 AS INTEGER) + 900000000
	WHERE learner_id=(SELECT learner_id FROM candidate)
	RETURNING learner_id, (SELECT chat_id FROM users WHERE tg_user_id=study_reminders.learner_id), lease_until`).Scan(&reminder.LearnerID, &reminder.ChatID, &reminder.LeaseUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return reminder, false, nil
	}

	return reminder, err == nil, err
}

func (s StudyReminders) Complete(ctx context.Context, reminder ports.StudyReminder, outcome ports.ReminderOutcome) error {
	var update string

	switch outcome {
	case ports.ReminderSent:
		// Cap the delay at a representable horizon well beyond a user's lifetime.
		update = `retry_count=retry_count+1, previous_days=interval_days,
		    interval_days=min(previous_days+interval_days, 1000000),
		    next_on=date('now', printf('+%d days', min(previous_days+interval_days, 1000000)))`
	case ports.ReminderUnavailable:
		update = "next_on=NULL"
	default:
		update = "next_on=date('now', '+1 days')"
	}

	_, err := s.db.ExecContext(ctx, `UPDATE study_reminders SET `+update+`, lease_until=NULL
		WHERE learner_id=?1 AND lease_until=?2`, reminder.LearnerID, reminder.LeaseUntil)

	return err
}
