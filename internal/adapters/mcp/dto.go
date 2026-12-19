package mcp

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"bot/internal/domain/question"
	"bot/internal/ports"
)

type decimalID int64

func (id *decimalID) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return ports.ErrCRUDInvalid
	}

	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number <= 0 || strconv.FormatInt(number, 10) != text {
		return ports.ErrCRUDInvalid
	}

	*id = decimalID(number)

	return nil
}

type Selector struct {
	ID  decimalID `json:"id"`
	Key string    `json:"key"`
}

func (s Selector) Criteria(kind question.Kind) ports.QuestionCriteria {
	return ports.QuestionCriteria{ID: int64(s.ID), ClientKey: s.Key, Kind: kind}
}

type ListInput struct {
	TagID   decimalID `json:"tagId"`
	AfterID decimalID `json:"afterId"`
	Limit   float64   `json:"limit"`
}

func (p ListInput) Page(kind question.Kind) (ports.QuestionCriteria, ports.QuestionOpts) {
	limit := int(p.Limit)
	if limit == 0 {
		limit = defaultPageSize
	}

	return ports.QuestionCriteria{Kind: kind, TagID: int64(p.TagID), AfterID: int64(p.AfterID)}, ports.QuestionOpts{Limit: limit}
}

type AnswerInput struct {
	ID      decimalID `json:"id"`
	Text    string    `json:"text"`
	Correct bool      `json:"correct"`
}

type CreateInput struct {
	Text    string        `json:"text"`
	TagID   decimalID     `json:"tagId"`
	Answers []AnswerInput `json:"answers"`
}

func (c CreateInput) State(kind question.Kind) question.State {
	return question.State{Kind: kind, Text: c.Text, TagID: int64(c.TagID), Answers: answerStates(c.Answers)}
}

func (c CreateInput) validate() error {
	if strings.TrimSpace(c.Text) == "" {
		return ports.ErrCRUDInvalid
	}

	return validateAnswers(c.Answers)
}

type PutInput struct {
	Selector
	CreateInput
}

type UpdateInput struct {
	ID    decimalID `json:"id"`
	Patch struct {
		Text    *string       `json:"text"`
		TagID   *decimalID    `json:"tagId"`
		Answers []AnswerInput `json:"answers"`
	} `json:"patch"`
}

func (u UpdateInput) State(kind question.Kind) (question.State, ports.QuestionFields) {
	state := question.State{ID: int64(u.ID), Kind: kind}

	var fields ports.QuestionFields

	if u.Patch.Text != nil {
		state.Text = *u.Patch.Text
		fields |= ports.QuestionText
	}

	if u.Patch.TagID != nil {
		state.TagID = int64(*u.Patch.TagID)
		fields |= ports.QuestionTag
	}

	if u.Patch.Answers != nil {
		state.Answers = answerStates(u.Patch.Answers)
		fields |= ports.QuestionAnswers
	}

	return state, fields
}

func (u UpdateInput) validate() error {
	if u.Patch.Text != nil && strings.TrimSpace(*u.Patch.Text) == "" {
		return ports.ErrCRUDInvalid
	}

	if u.Patch.Answers != nil {
		return validateAnswers(u.Patch.Answers)
	}

	return nil
}

type BatchInput[T any] struct {
	Items []T
}

func (b *BatchInput[T]) UnmarshalJSON(raw []byte) error {
	var value struct {
		Items []json.RawMessage `json:"items"`
	}

	if err := json.Unmarshal(raw, &value); err != nil {
		return ports.ErrCRUDInvalid
	}

	b.Items = make([]T, len(value.Items))
	for i, item := range value.Items {
		if err := decodeInput(item, &b.Items[i]); err != nil {
			return &ports.CRUDItemError{Index: i, Err: err}
		}
	}

	return nil
}

func decodeInput(raw []byte, target any) error {
	if err := json.Unmarshal(raw, target); err != nil {
		return err
	}

	if value, ok := target.(interface{ validate() error }); ok {
		return value.validate()
	}

	return nil
}

func validateAnswers(answers []AnswerInput) error {
	correct := 0
	ids := make(map[decimalID]bool, len(answers))

	for _, answer := range answers {
		if strings.TrimSpace(answer.Text) == "" || answer.ID != 0 && ids[answer.ID] {
			return ports.ErrCRUDInvalid
		}

		ids[answer.ID] = true
		if answer.Correct {
			correct++
		}
	}

	if correct != 1 {
		return ports.ErrCRUDInvalid
	}

	return nil
}

func answerStates(answers []AnswerInput) []question.Answer {
	result := make([]question.Answer, len(answers))
	for i, answer := range answers {
		result[i] = question.Answer{ID: int64(answer.ID), Text: answer.Text, Correct: answer.Correct}
	}

	return result
}

type Card struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	TagID   string   `json:"tagId"`
	Answers []Answer `json:"answers"`
}

type Answer struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

func CardFromState(state question.State) Card {
	kind := "question"
	if state.Kind == question.Task {
		kind = "task"
	}

	answers := make([]Answer, 0, len(state.Answers))
	for _, answer := range state.Answers {
		if !answer.Deleted {
			answers = append(answers, Answer{ID: strconv.FormatInt(answer.ID, 10), Text: answer.Text, Correct: answer.Correct})
		}
	}

	slices.SortFunc(answers, func(a, b Answer) int {
		if len(a.ID) != len(b.ID) {
			return len(a.ID) - len(b.ID)
		}

		return strings.Compare(a.ID, b.ID)
	})

	return Card{ID: strconv.FormatInt(state.ID, 10), Kind: kind, Text: state.Text, TagID: strconv.FormatInt(state.TagID, 10), Answers: answers}
}
