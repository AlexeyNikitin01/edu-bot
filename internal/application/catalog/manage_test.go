package catalog

import (
	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"context"
	"errors"
	"testing"
	"time"
)

type manageFake struct {
	CatalogRead
	CatalogWrite
	state        question.State
	tagPageCalls []int
}

func (m *manageFake) Tags(_ context.Context, _ learner.ID, index int) (Page[tag.TopicState], error) {
	m.tagPageCalls = append(m.tagPageCalls, index)
	return Page[tag.TopicState]{Index: index, Size: 10, Total: 11}, nil
}
func (m *manageFake) Question(_ context.Context, _ learner.ID, id int64) (QuestionDetail, error) {
	if id != 7 {
		return QuestionDetail{}, ErrMissing
	}
	return QuestionDetail{State: m.state, Tag: "Go"}, nil
}
func (m *manageFake) QuestionByAnswer(_ context.Context, _ learner.ID, id int64) (int64, error) {
	if id != 1 {
		return 0, ErrMissing
	}
	return 7, nil
}
func (m *manageFake) ChangeQuestion(_ context.Context, _ learner.ID, id int64, _ string, change func(*question.Aggregate, int64) error) error {
	if id != 7 {
		return ErrMissing
	}
	q, err := question.Restore(m.state)
	if err != nil {
		return err
	}
	if err = change(q, 0); err != nil {
		return err
	}
	m.state = q.State()
	return nil
}

func TestManagementEditsAndPageFallback(t *testing.T) {
	repo := &manageFake{state: question.State{ID: 7, TagID: 4, Text: "Вопрос", Kind: question.Card,
		Answers: []question.Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true}}}}
	drafts := memoryDrafts{}
	m := NewManagement(repo, repo, NewCreation(drafts, nil, time.Now))
	p, err := m.Tags(t.Context(), 21, 5)
	if err != nil || p.Index != 1 || len(repo.tagPageCalls) != 2 {
		t.Fatalf("страница %+v, ошибка %v", p, err)
	}
	if err = m.BeginEdit(t.Context(), 21, AnswerText, 2); !errors.Is(err, ErrMissing) {
		t.Fatalf("недоступный ответ: %v", err)
	}
	if err = m.BeginEdit(t.Context(), 21, AnswerText, 1); err != nil {
		t.Fatal(err)
	}
	if field, err := m.Edit(t.Context(), 21, "Новый ответ"); err != nil || field != AnswerText || repo.state.Answers[0].Text != "Новый ответ" {
		t.Fatalf("изменение ответа: %+v %v", repo.state, err)
	}
	if _, exists := drafts[21]; exists {
		t.Fatal("черновик не удалён")
	}
}
