package ports

import (
	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
)

type LearnerRecord struct {
	Learner      learner.Learner
	Registration Registration
}

type LearnerCriteria struct {
	ID learner.ID
}

type LearnerOpts struct{}

type TagCriteria struct {
	ID   int64
	Name string
}

type TagOpts struct {
	TogglePaused     bool
	AttachQuestionID int64
}

type QuestionCriteria struct {
	ID    int64
	TagID int64
}

type QuestionOpts struct{}

type AnswerCriteria struct {
	ID         int64
	QuestionID int64
}

type AnswerOpts struct{}

type ProgressCriteria struct {
	ID         int64
	QuestionID int64
}

type ProgressOpts struct{}

type DraftCriteria struct {
	LearnerID learner.ID
}

type DraftOpts struct{}

type (
	LearnerCRUD  = CRUD[LearnerRecord, LearnerCriteria, LearnerOpts]
	TagCRUD      = CRUD[tag.TopicState, TagCriteria, TagOpts]
	QuestionCRUD = CRUD[question.State, QuestionCriteria, QuestionOpts]
	AnswerCRUD   = CRUD[question.Answer, AnswerCriteria, AnswerOpts]
	ProgressCRUD = CRUD[progress.State, ProgressCriteria, ProgressOpts]
	DraftCRUD    = CRUD[Draft, DraftCriteria, DraftOpts]
)
