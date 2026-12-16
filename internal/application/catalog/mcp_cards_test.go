package catalog

import (
	"context"
	"errors"
	"testing"

	"bot/internal/domain/question"
	"bot/internal/ports"
)

type questionStoreStub struct {
	ports.QuestionCRUD
	create func(ports.Filter[ports.QuestionCriteria], question.State) (question.State, error)
}

func (s questionStoreStub) Create(_ context.Context, f ports.Filter[ports.QuestionCriteria], q question.State, _ ports.Opts[ports.QuestionOpts]) (question.State, error) {
	return s.create(f, q)
}

func TestMCPCardCreation(t *testing.T) {
	for _, tt := range []struct {
		name  string
		scope ports.CRUDScope
		input question.State
		want  error
	}{
		{"ordinary question", ports.CRUDScope{LearnerID: 21}, question.State{TagID: 5, Text: "ЗАДАЧА в тексте", Answers: []question.Answer{{Text: "да", Correct: true}}}, nil},
		{"invalid scope", ports.CRUDScope{}, question.State{}, ErrMCPUnauthorized},
		{"blank text", ports.CRUDScope{LearnerID: 21}, question.State{TagID: 5, Text: " "}, ports.ErrCRUDInvalid},
		{"existing answer", ports.CRUDScope{LearnerID: 21}, question.State{TagID: 5, Text: "Q", Answers: []question.Answer{{ID: 2, Text: "да", Correct: true}}}, ports.ErrCRUDInvalid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := questionStoreStub{create: func(f ports.Filter[ports.QuestionCriteria], q question.State) (question.State, error) {
				if tt.want != nil || f.Scope != tt.scope || f.Criteria.Kind != question.Card || q.Kind != question.Card {
					t.Fatal("unexpected repository call")
				}

				q.ID = 9
				q.Answers = append(q.Answers, question.Answer{ID: 8, Deleted: true})

				return q, nil
			}}

			got, err := NewMCPCardService(store, question.Card).Create(t.Context(), tt.scope, tt.input)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			if tt.want == nil && (got.ID != 9 || len(got.Answers) != 1) {
				t.Fatalf("unexpected card: %+v", got)
			}
		})
	}
}
