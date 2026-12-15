package catalog

import "errors"

type Step int

const (
	TagStep Step = iota + 1
	TitleStep
	AnswerStep
	SavingStep
	CompleteStep
)

var (
	ErrNoDraft      = errors.New("черновик не найден")
	ErrWrongStep    = errors.New("действие не относится к текущему шагу черновика")
	ErrEmptyInput   = errors.New("значение не может быть пустым")
	ErrSaveUnknown  = errors.New("результат сохранения не подтверждён")
	ErrDraftCleanup = errors.New("карточка сохранена, черновик не очищен")
)

type Draft struct {
	Step             Step
	Question         string
	Tag              string
	Answers          []string
	TagID            int64
	QuestionIDByTag  int64
	QuestionIDByName int64
	AnswerID         int64
}

func (d Draft) Editing() bool {
	return d.TagID != 0 || d.QuestionIDByTag != 0 || d.QuestionIDByName != 0 || d.AnswerID != 0
}
