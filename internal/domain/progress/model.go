package progress

import (
	"bot/internal/domain/learner"
	"errors"
	"time"
)

var ErrInvalidProgress = errors.New("недопустимый учебный прогресс")

type State struct {
	ID         int64
	LearnerID  learner.ID
	QuestionID int64
	Correct    int64
	Wrong      int64
	Series     int64
	Next       time.Time
	Active     bool
	Paused     bool
	Deleted    bool
}

func Initial(id learner.ID, now time.Time) (State, error) {
	if id <= 0 || now.IsZero() {
		return State{}, ErrInvalidProgress
	}

	return State{LearnerID: id, Next: now.Add(5 * time.Minute), Active: true}, nil
}
