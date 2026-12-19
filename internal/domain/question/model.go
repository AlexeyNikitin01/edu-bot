package question

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Kind uint8

const (
	Card Kind = iota + 1
	Task
)

// MaxTextLength is measured in UTF-16 code units to fit question lists in Telegram.
const MaxTextLength = 1000

var (
	ErrInvalidQuestion = errors.New("недопустимый вопрос или набор ответов")
	ErrTextTooLong     = fmt.Errorf("Текст вопроса должен содержать не более %d символов.", MaxTextLength)
	ErrAnswerNotFound  = errors.New("ответ не принадлежит вопросу или удалён")
	ErrDeleted         = errors.New("вопрос удалён")
)

type State struct {
	ID      int64
	TagID   int64
	Text    string
	Kind    Kind
	Answers []Answer
	Deleted bool
}

type Aggregate struct {
	state State
}

func NewAggregate(tagID int64, text string, answers []string) (*Aggregate, error) {
	if err := ValidateTextLength(text); err != nil {
		return nil, err
	}

	kind := Card
	if strings.HasPrefix(text, "ЗАДАЧА") {
		kind = Task
	}

	children := make([]Answer, len(answers))
	for i, answer := range answers {
		children[i] = Answer{Text: answer, Correct: i == 0}
	}

	return buildAggregate(State{TagID: tagID, Text: text, Kind: kind, Answers: children})
}

func ValidateTextLength(text string) error {
	length := 0
	for _, r := range text {
		length++
		if r > 0xffff {
			length++
		}
		if length > MaxTextLength {
			return ErrTextTooLong
		}
	}
	return nil
}

func Restore(state State) (*Aggregate, error) {
	if state.ID <= 0 {
		return nil, ErrInvalidQuestion
	}

	ids := make(map[int64]struct{}, len(state.Answers))
	for _, answer := range state.Answers {
		if _, duplicate := ids[answer.ID]; duplicate || answer.ID <= 0 || answer.QuestionID != state.ID {
			return nil, ErrInvalidQuestion
		}

		ids[answer.ID] = struct{}{}
	}

	return buildAggregate(state)
}

func buildAggregate(state State) (*Aggregate, error) {
	if state.TagID <= 0 || strings.TrimSpace(state.Text) == "" || state.Kind != Card && state.Kind != Task {
		return nil, ErrInvalidQuestion
	}

	correct := 0

	for _, answer := range state.Answers {
		if answer.Deleted {
			continue
		}

		if strings.TrimSpace(answer.Text) == "" {
			return nil, ErrInvalidQuestion
		}

		if answer.Correct {
			correct++
		}
	}

	if !state.Deleted && correct != 1 {
		return nil, ErrInvalidQuestion
	}

	state.Answers = slices.Clone(state.Answers)

	return &Aggregate{state: state}, nil
}

func (q *Aggregate) State() State {
	state := q.state
	state.Answers = slices.Clone(state.Answers)

	return state
}

func (q *Aggregate) Rename(text string) error {
	if q.state.Deleted {
		return ErrDeleted
	}

	if strings.TrimSpace(text) == "" {
		return ErrInvalidQuestion
	}
	if text == q.state.Text {
		return nil
	}
	if err := ValidateTextLength(text); err != nil {
		return err
	}

	q.state.Text = text

	return nil
}

func (q *Aggregate) Move(tagID int64) error {
	if q.state.Deleted {
		return ErrDeleted
	}

	if tagID <= 0 {
		return ErrInvalidQuestion
	}

	q.state.TagID = tagID

	return nil
}

func (q *Aggregate) EditAnswer(id int64, text string) error {
	if q.state.Deleted {
		return ErrDeleted
	}

	if strings.TrimSpace(text) == "" {
		return ErrInvalidQuestion
	}

	for i, answer := range q.state.Answers {
		if id > 0 && answer.ID == id && !answer.Deleted {
			q.state.Answers[i].Text = text
			return nil
		}
	}

	return ErrAnswerNotFound
}

func (q *Aggregate) Delete() {
	q.state.Deleted = true
}
