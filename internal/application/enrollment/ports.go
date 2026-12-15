package enrollment

import (
	"bot/internal/domain/learner"
	"context"
)

type Registration struct {
	ID     learner.ID
	ChatID int64
	Name   string
}

type Learners interface {
	Find(context.Context, learner.ID) (learner.Learner, bool, error)
	Register(context.Context, Registration) (learner.Learner, error)
}
