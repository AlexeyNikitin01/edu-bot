package ports

import (
	"context"
	"errors"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
)

var (
	ErrNotFound  = errors.New("карточка не найдена")
	ErrAmbiguous = errors.New("прогресс определён неоднозначно")
)

type Card struct {
	ID                    int64
	TagID                 int64
	Text, Tag, Answer     string
	Active, Task          bool
	AudioEnabled          bool
	Shown, Correct, Wrong int64
}

type Rating struct {
	QuestionID int64
	PollID     string
	Option     int
	Correct    bool
	Event      string
	Owner      string
	Practice   bool
}

type Reviews interface {
	Card(context.Context, learner.ID, int64) (Card, error)
	Nearest(context.Context, learner.ID, time.Time) (time.Time, error)
	Apply(context.Context, learner.ID, Rating, func(progress.State, bool) (progress.State, error)) (progress.State, error)
	Drop(context.Context, learner.ID, int64) error
	Toggle(context.Context, learner.ID, int64) error
}

type DueCards interface {
	DueLearners(context.Context, time.Time) ([]learner.ID, error)
	DueCard(ctx context.Context, id learner.ID, now time.Time, previousQuestion int64) (Card, error)
	RecordShown(context.Context, learner.ID, Card) error
}

type Claim struct {
	Owner      string
	QuestionID int64
}

type Reservations interface {
	Replace(ctx context.Context, id learner.ID, current, next Claim) (bool, error)
	Current(context.Context, learner.ID) (Claim, error)
	Release(context.Context, learner.ID, Claim) error
}

type SendOutcome uint8

const (
	Sent SendOutcome = iota + 1
	Rejected
	Unknown
)

type Delivery interface {
	Send(context.Context, learner.ID, Card, string) SendOutcome
}
