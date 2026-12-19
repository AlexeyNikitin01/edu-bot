package ports

import (
	"context"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
)

var ErrMissing = errors.New("вопрос или тег недоступен")

type QuestionRow struct {
	ID     int64
	Text   string
	Active bool
}

type QuestionDetail struct {
	State question.State
	Tag   string
}

type BrowseKind uint8

const (
	BrowseTags BrowseKind = iota
	BrowseQuestions
	BrowseTasks
	BrowseTaskTags
)

type BrowseFilter struct {
	Kind        BrowseKind
	Query       string
	TagID       int64
	CreatedDays int
	Pause       int // 0 — все, 1 — активные, 2 — на паузе
	Due         int // 0 — все, 1 — готовы, 2 — позже
}

type BrowseRow struct {
	ID     int64
	Title  string
	Tag    string
	Active bool
}

type CatalogRead interface {
	Browse(context.Context, learner.ID, BrowseFilter, int) (Page[BrowseRow], error)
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

type TagUpdater interface {
	Update(context.Context, Filter[TagCriteria], tag.TopicState, Opts[TagOpts]) (tag.TopicState, error)
}
