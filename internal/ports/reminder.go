package ports

import (
	"context"
	"time"

	"bot/internal/domain/learner"
)

type StudyReminder struct {
	LearnerID  learner.ID
	ChatID     int64
	LeaseUntil time.Time
}

type ReminderOutcome int

const (
	ReminderRetry ReminderOutcome = iota
	ReminderSent
	ReminderUnavailable
)

type StudyReminderQueue interface {
	Claim(context.Context) (StudyReminder, bool, error)
	Complete(context.Context, StudyReminder, ReminderOutcome) error
}
