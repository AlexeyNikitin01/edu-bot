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
	ID        int64
	TagID     int64
	Kind      question.Kind
	AfterID   int64
	ClientKey string
}

const QuestionClientKeyPattern = "^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"

type QuestionFields uint8

const (
	QuestionText QuestionFields = 1 << iota
	QuestionTag
	QuestionAnswers
)

type QuestionOpts struct {
	Limit       int
	PatchFields QuestionFields
	NewTagName  string
}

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
