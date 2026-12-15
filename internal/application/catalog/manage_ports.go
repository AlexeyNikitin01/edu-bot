package catalog

import (
	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"context"
	"errors"
	"time"
)

var ErrMissing = errors.New("вопрос или тег недоступен")

type QuestionRow struct {
	ID     int64
	Text   string
	Active bool
	Next   time.Time
}

type QuestionDetail struct {
	State question.State
	Tag   string
}

type CatalogRead interface {
	Tags(context.Context, learner.ID, int) (Page[tag.TopicState], error)
	Questions(context.Context, learner.ID, string, int) (Page[QuestionRow], error)
	Question(context.Context, learner.ID, int64) (QuestionDetail, error)
	Tag(context.Context, learner.ID, int64) (tag.TopicState, error)
	QuestionByAnswer(context.Context, learner.ID, int64) (int64, error)
}

type CatalogWrite interface {
	ChangeQuestion(context.Context, learner.ID, int64, string, func(*question.Aggregate, int64) error) error
	ChangeTag(context.Context, learner.ID, int64, func(*tag.Topic) error) error
	DeleteTagQuestions(context.Context, learner.ID, string) error
	Toggle(context.Context, learner.ID, int64) error
}
