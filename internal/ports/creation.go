package ports

import (
	"context"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
)

type Drafts interface {
	Get(context.Context, learner.ID) (Draft, bool, error)
	Put(context.Context, learner.ID, Draft) error
	Delete(context.Context, learner.ID) error
}

var ErrSaveUnknown = errors.New("результат сохранения не подтверждён")

type QuestionWriter interface {
	Create(context.Context, string, func(int64) (question.State, progress.State, error)) error
}
