package catalog

import (
	"context"
	"errors"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

type tagUpdateFunc func(context.Context, ports.Filter[ports.TagCriteria], tag.TopicState, ports.Opts[ports.TagOpts]) (tag.TopicState, error)

func (update tagUpdateFunc) Update(ctx context.Context, filter ports.Filter[ports.TagCriteria], value tag.TopicState, opts ports.Opts[ports.TagOpts]) (tag.TopicState, error) {
	return update(ctx, filter, value, opts)
}

func TestManagementPauseCRUDOptions(t *testing.T) {
	calls := 0
	management := NewManagement(nil, nil, nil).WithTagUpdater(tagUpdateFunc(func(ctx context.Context, filter ports.Filter[ports.TagCriteria], _ tag.TopicState, opts ports.Opts[ports.TagOpts]) (tag.TopicState, error) {
		calls++

		if ctx != t.Context() || filter.Scope.LearnerID != 21 || filter.Criteria.ID != 81 || !opts.Entity.TogglePaused || !opts.Repository.LockForUpdate || opts.Decorator.Source != ports.CRUDSourceCatalog {
			t.Fatalf("контекст, фильтр или настройки не переданы: %+v, %+v", filter, opts)
		}

		return tag.TopicState{}, ports.ErrCRUDNotFound
	}))

	if err := management.Pause(t.Context(), 21, 81); !errors.Is(err, ports.ErrMissing) || calls != 1 {
		t.Fatalf("результат переключения: %v, число вызовов %d", err, calls)
	}
}

type manageFake struct {
	ports.CatalogRead
	ports.CatalogWrite
	state        question.State
	tagPageCalls []int
}

func (m *manageFake) Tags(_ context.Context, _ learner.ID, index int) (ports.Page[tag.TopicState], error) {
	m.tagPageCalls = append(m.tagPageCalls, index)
	return ports.Page[tag.TopicState]{Index: index, Size: 10, Total: 11}, nil
}
func (m *manageFake) Question(_ context.Context, _ learner.ID, id int64) (ports.QuestionDetail, error) {
	if id != 7 {
		return ports.QuestionDetail{}, ports.ErrMissing
	}

	return ports.QuestionDetail{State: m.state, Tag: "Go"}, nil
}
func (m *manageFake) QuestionByAnswer(_ context.Context, _ learner.ID, id int64) (int64, error) {
	if id != 1 {
		return 0, ports.ErrMissing
	}

	return 7, nil
}
func (m *manageFake) ChangeQuestion(_ context.Context, _ learner.ID, id int64, _ string, change func(*question.Aggregate, int64) error) error {
	if id != 7 {
		return ports.ErrMissing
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

	if err = m.BeginEdit(t.Context(), 21, AnswerText, 2); !errors.Is(err, ports.ErrMissing) {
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
