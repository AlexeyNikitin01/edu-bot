package postgres_test

import (
	"errors"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func TestMCPCreateTagWithQuestion(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	exec("ALTER TABLE answers ADD CHECK (answer <> 'rejected')")

	service := catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Card)
	owner := ports.CRUDScope{LearnerID: 21}

	for _, tt := range []struct {
		name, tagName, answer string
		scope                 ports.CRUDScope
		want                  error
	}{
		{"first question", "  История  ", "да", owner, nil},
		{"existing own tag", "История", "да", owner, ports.ErrCRUDConflict},
		{"existing foreign tag", "История", "да", ports.CRUDScope{LearnerID: 22}, ports.ErrCRUDConflict},
		{"question write rolls back tag", "Тег с откатом", "rejected", owner, ports.ErrCRUDConflict},
		{"retry after rollback", "Тег с откатом", "да", owner, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state := question.State{Text: "Первый вопрос", Answers: []question.Answer{{Text: tt.answer, Correct: true}}}

			topic, card, err := service.CreateWithTag(ctx, tt.scope, tt.tagName, state)
			if !errors.Is(err, tt.want) {
				t.Fatalf("create tag returned %v, want %v", err, tt.want)
			}

			if err != nil {
				if topic.ID != 0 || card.ID != 0 {
					t.Fatal("failed transaction returned saved data")
				}

				return
			}

			saved, err := service.Get(ctx, tt.scope, ports.QuestionCriteria{ID: card.ID})
			if err != nil || saved.TagID != topic.ID || len(saved.Answers) != 1 || saved.Text != state.Text {
				t.Fatalf("first question was not saved: %+v, %v", saved, err)
			}
		})
	}

	var historyQuestions int

	err := conn.QueryRowContext(ctx, `SELECT count(*) FROM questions q JOIN tags t ON t.id=q.tag_id WHERE t.tag='История'`).Scan(&historyQuestions)
	if err != nil || historyQuestions != 1 {
		t.Fatalf("questions under История: %d, %v", historyQuestions, err)
	}
}
