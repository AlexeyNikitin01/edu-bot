package catalog

import (
	"context"
	"errors"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

type memoryDrafts map[learner.ID]ports.Draft

func (m memoryDrafts) Get(_ context.Context, id learner.ID) (ports.Draft, bool, error) {
	d, ok := m[id]
	return d, ok, nil
}
func (m memoryDrafts) Put(_ context.Context, id learner.ID, draft ports.Draft) error {
	m[id] = draft
	return nil
}
func (m memoryDrafts) Delete(_ context.Context, id learner.ID) error {
	delete(m, id)
	return nil
}

type creationWriter struct {
	writes   []question.State
	progress []progress.State
	fail     error
}

func (w *creationWriter) Create(_ context.Context, tag string, build func(int64) (question.State, progress.State, error)) error {
	if tag != "Go" {
		return errors.New("неверный тег")
	}

	q, state, err := build(4)
	if err != nil {
		return err
	}

	if w.fail != nil {
		return w.fail
	}

	w.writes = append(w.writes, q)
	w.progress = append(w.progress, state)

	return nil
}

func TestCreationDialog(t *testing.T) {
	for _, tt := range []struct {
		name string
		stop bool
	}{
		{"сохранение", false},
		{"отмена после ввода тега", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Unix(100, 0)
			drafts, writer := memoryDrafts{}, &creationWriter{}

			c := NewCreation(drafts, writer, func() time.Time { return now })
			if err := c.Begin(t.Context(), 21); err != nil {
				t.Fatal(err)
			}

			if step, err := c.Advance(t.Context(), 21, "Go", true); err != nil || step != ports.TitleStep {
				t.Fatalf("тег: %v %v", step, err)
			}

			if tt.stop {
				if err := c.Cancel(t.Context(), 21); err != nil {
					t.Fatal(err)
				}
			} else {
				if step, err := c.Advance(t.Context(), 21, "Вопрос", false); err != nil || step != ports.AnswerStep {
					t.Fatalf("вопрос: %v %v", step, err)
				}

				if step, err := c.Advance(t.Context(), 21, "Ответ", false); err != nil || step != ports.CompleteStep {
					t.Fatalf("ответ: %v %v", step, err)
				}

				if len(writer.writes) != 1 || writer.writes[0].Answers[0].Text != "Ответ" ||
					!writer.progress[0].Next.Equal(now.Add(5*time.Minute)) {
					t.Fatal("неверные данные сохранённой карточки")
				}
			}

			if _, found := drafts[21]; found || tt.stop && len(writer.writes) != 0 {
				t.Fatal("неверное состояние после завершения")
			}
		})
	}
}

func TestImportMixedAndDraftRetry(t *testing.T) {
	drafts, writer := memoryDrafts{21: {Step: ports.AnswerStep, Tag: "Go", Question: "Вопрос"}}, &creationWriter{}
	c := NewCreation(drafts, writer, time.Now)

	result := c.Import(t.Context(), 21, [][]string{{"Вопрос", "Go", "Ответ", ""}, {"Пустой", "Go", ""}, {"Короткая"}})
	if result.Saved != 1 || len(result.Issues) != 2 || result.Issues[0].Line != 2 || result.Issues[1].Line != 3 {
		t.Fatalf("результат: %+v", result)
	}

	for _, tt := range []struct {
		failure error
		step    ports.Step
	}{{errors.New("откат"), ports.AnswerStep}, {ports.ErrSaveUnknown, ports.SavingStep}} {
		drafts[21] = ports.Draft{Step: ports.AnswerStep, Tag: "Go", Question: "Вопрос"}

		writer.fail = tt.failure
		if _, err := c.Advance(t.Context(), 21, "Ответ", false); !errors.Is(err, tt.failure) || drafts[21].Step != tt.step {
			t.Fatalf("после сбоя %v получены %v и шаг %d", tt.failure, err, drafts[21].Step)
		}
	}
}
