package postgres_test

import (
	"errors"
	"strings"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func TestMCPQuestionsIntegration(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	exec("UPDATE questions SET is_task=true WHERE id=2")
	exec("INSERT INTO answers(question_id,answer,deleted_at) VALUES (1,'старый',now())")

	cards := catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Card)
	botCatalog := postgres.NewCatalogStore(conn, nil)
	scope := ports.CRUDScope{LearnerID: 21}
	tooLong := strings.Repeat("я", question.MaxTextLength+1)

	_, err := cards.Create(ctx, scope, question.State{TagID: 1, Text: tooLong, Answers: []question.Answer{{Text: "да", Correct: true}}})
	if !errors.Is(err, question.ErrTextTooLong) {
		t.Fatalf("create oversized card: %v", err)
	}

	original, err := cards.Get(ctx, scope, ports.QuestionCriteria{ID: 1})
	if err != nil || len(original.Answers) != 1 {
		t.Fatalf("legacy card = %+v, error = %v", original, err)
	}

	saved, err := cards.Create(ctx, scope, question.State{TagID: 1, Text: "новый", Answers: []question.Answer{{Text: "да", Correct: true}}})
	if err != nil || len(saved.Answers) != 1 {
		t.Fatalf("create = %+v, error = %v", saved, err)
	}

	var progressID int64
	if err := conn.QueryRowContext(ctx, "SELECT id FROM users_questions WHERE user_id=21 AND question_id=$1 AND is_edu AND deleted_at IS NULL", saved.ID).Scan(&progressID); err != nil {
		t.Fatal(err)
	}

	page, cursor, err := cards.List(ctx, scope, ports.QuestionCriteria{TagID: 1}, 1)
	if err != nil || len(page) != 1 || page[0].ID != 1 || cursor != 1 {
		t.Fatalf("first page = %+v, next = %d, error = %v", page, cursor, err)
	}

	page, cursor, err = cards.List(ctx, scope, ports.QuestionCriteria{AfterID: cursor}, 2)
	if err != nil || len(page) != 1 || page[0].ID != saved.ID || cursor != 0 {
		t.Fatalf("final page = %+v, next = %d, error = %v", page, cursor, err)
	}

	patched, err := cards.Update(ctx, scope, question.State{ID: saved.ID, Text: "обновлён"}, ports.QuestionText)
	if err != nil || patched.TagID != saved.TagID || len(patched.Answers) != 1 || patched.Answers[0] != saved.Answers[0] {
		t.Fatalf("patch = %+v, error = %v", patched, err)
	}

	visible, err := botCatalog.Question(ctx, 21, saved.ID)
	if err != nil || visible.State.Text != "обновлён" {
		t.Fatalf("catalog = %+v, error = %v", visible, err)
	}

	for _, tt := range []struct {
		name string
		call func() error
		want error
	}{
		{"wrong kind read", func() error { _, err := cards.Get(ctx, scope, ports.QuestionCriteria{ID: 2}); return err }, ports.ErrCRUDNotFound},
		{"wrong kind update", func() error {
			_, err := cards.Update(ctx, scope, question.State{ID: 2, Text: "нет"}, ports.QuestionText)
			return err
		}, ports.ErrCRUDNotFound},
		{"wrong kind delete", func() error { return cards.Delete(ctx, scope, 2) }, ports.ErrCRUDNotFound},
		{"oversized title", func() error {
			_, err := cards.Update(ctx, scope, question.State{ID: saved.ID, Text: tooLong}, ports.QuestionText)
			return err
		}, question.ErrTextTooLong},
		{"foreign answer", func() error {
			foreign := question.Answer{ID: original.Answers[0].ID, Text: "да", Correct: true}

			_, err := cards.Update(ctx, scope, question.State{ID: saved.ID, Text: "не сохранится", Answers: []question.Answer{foreign}}, ports.QuestionText|ports.QuestionAnswers)

			return err
		}, question.ErrInvalidQuestion},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}

	visible, err = botCatalog.Question(ctx, 21, saved.ID)
	if err != nil || visible.State.Text != "обновлён" {
		t.Fatalf("catalog after rejected update = %+v, error = %v", visible, err)
	}

	if err := botCatalog.ChangeQuestion(ctx, 21, saved.ID, "", func(card *question.Aggregate, _ int64) error {
		return card.Rename("изменён в каталоге")
	}); err != nil {
		t.Fatal(err)
	}

	updated, err := cards.Get(ctx, scope, ports.QuestionCriteria{ID: saved.ID})
	if err != nil || updated.Text != "изменён в каталоге" {
		t.Fatalf("MCP after catalog edit = %+v, error = %v", updated, err)
	}

	if err := cards.Delete(ctx, scope, saved.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := botCatalog.Question(ctx, 21, saved.ID); !errors.Is(err, ports.ErrMissing) {
		t.Fatalf("catalog after deletion: %v", err)
	}

	var deleted bool
	if err := conn.QueryRowContext(ctx, "SELECT deleted_at IS NOT NULL FROM users_questions WHERE id=$1", progressID).Scan(&deleted); err != nil || !deleted {
		t.Fatalf("progress removed = %v, error = %v", deleted, err)
	}

	if _, err := conn.ExecContext(ctx, "UPDATE questions SET question=$1 WHERE id=1", tooLong); err != nil {
		t.Fatal(err)
	}
	answer := original.Answers[0]
	answer.Text = "новый ответ"
	legacy, err := cards.Update(ctx, scope, question.State{ID: 1, Answers: []question.Answer{answer}}, ports.QuestionAnswers)
	if err != nil || legacy.Text != tooLong || len(legacy.Answers) != 1 || legacy.Answers[0].Text != answer.Text {
		t.Fatalf("answer update for existing oversized card failed: %v", err)
	}
}
