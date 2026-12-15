package ports

import (
	"context"

	"bot/internal/domain/learner"
)

type Topic struct {
	ID   int64
	Name string
}

type PracticeCards interface {
	Topics(context.Context, learner.ID) ([]Topic, error)
	Pick(context.Context, learner.ID, Topic, int64) (Card, error)
}
