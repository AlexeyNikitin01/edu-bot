package catalog

import (
	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"context"
)

type Drafts interface {
	Get(context.Context, learner.ID) (Draft, bool, error)
	Put(context.Context, learner.ID, Draft) error
	Delete(context.Context, learner.ID) error
}

type QuestionWriter interface {
	Create(context.Context, string, func(int64) (question.State, progress.State, error)) error
}
