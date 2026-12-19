package ports

import (
	"context"

	"bot/internal/domain/learner"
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

type Identifier interface {
	Identify(context.Context, Registration) (learner.Learner, error)
}
