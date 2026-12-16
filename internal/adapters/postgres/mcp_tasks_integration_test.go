package postgres_test

import (
	"errors"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/application/study"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func TestMCPTasksIntegration(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	exec("UPDATE questions SET question='ЗАДАЧА: прежняя', is_task=true WHERE id=2")

	store := postgres.NewQuestionCRUD(conn)
	tasks := catalog.NewMCPCardService(store, question.Task)
	questions := catalog.NewMCPCardService(store, question.Card)
	practice := study.NewPractice(postgres.NewPracticeStore(conn, nil), nil)
	scope := ports.CRUDScope{LearnerID: 21}

	legacy, err := tasks.Get(ctx, scope, ports.QuestionCriteria{ID: 2})
	if err != nil || legacy.Kind != question.Task || legacy.Text != "ЗАДАЧА: прежняя" {
		t.Fatalf("stored task = %+v, error = %v", legacy, err)
	}

	created, err := tasks.Create(ctx, scope, question.State{TagID: 1, Text: "Сколько будет 2+2?", Answers: []question.Answer{{Text: "4", Correct: true}}})
	if err != nil || created.Kind != question.Task || len(created.Answers) != 1 {
		t.Fatalf("created task = %+v, error = %v", created, err)
	}

	ordinary, err := questions.Get(ctx, scope, ports.QuestionCriteria{ID: 1})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tasks.Get(ctx, scope, ports.QuestionCriteria{ID: ordinary.ID}); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("ordinary question through tasks: %v", err)
	}

	if _, err := questions.Get(ctx, scope, ports.QuestionCriteria{ID: created.ID}); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("task through questions: %v", err)
	}

	visible, err := practice.Next(ctx, scope.LearnerID, ports.Topic{ID: 1})
	if err != nil || visible.ID != created.ID || !visible.Task || visible.Answer != "4" {
		t.Fatalf("practice task = %+v, error = %v", visible, err)
	}

	patch := question.State{ID: created.ID, Answers: []question.Answer{{Text: "четыре", Correct: true}}}

	updated, err := tasks.Update(ctx, scope, patch, ports.QuestionAnswers)
	if err != nil || updated.ID != created.ID || updated.Kind != question.Task || updated.Text != created.Text {
		t.Fatalf("updated task = %+v, error = %v", updated, err)
	}

	page, cursor, err := tasks.List(ctx, scope, ports.QuestionCriteria{TagID: 1}, 10)
	if err != nil || len(page) != 1 || page[0].ID != created.ID || cursor != 0 || len(page[0].Answers) != 1 || page[0].Answers[0].Text != "четыре" {
		t.Fatalf("task list = %+v, cursor = %d, error = %v", page, cursor, err)
	}

	visible, err = practice.Next(ctx, scope.LearnerID, ports.Topic{ID: 1})
	if err != nil || visible.ID != created.ID || visible.Answer != "четыре" {
		t.Fatalf("practice after update = %+v, error = %v", visible, err)
	}

	botCatalog := postgres.NewCatalogStore(conn, nil)
	if err := botCatalog.ChangeQuestion(ctx, 21, created.ID, "", func(card *question.Aggregate, _ int64) error {
		return card.Rename("Изменено в каталоге")
	}); err != nil {
		t.Fatal(err)
	}

	fromCatalog, err := tasks.Get(ctx, scope, ports.QuestionCriteria{ID: created.ID})
	if err != nil || fromCatalog.Text != "Изменено в каталоге" || fromCatalog.Kind != question.Task {
		t.Fatalf("MCP after catalog edit = %+v, error = %v", fromCatalog, err)
	}

	if err := tasks.Delete(ctx, scope, created.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := practice.Next(ctx, scope.LearnerID, ports.Topic{ID: 1}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("practice after delete: %v", err)
	}

	stillVisible, err := questions.Get(ctx, scope, ports.QuestionCriteria{ID: ordinary.ID})
	if err != nil || stillVisible.Text != ordinary.Text || len(stillVisible.Answers) != 1 || stillVisible.Answers[0] != ordinary.Answers[0] {
		t.Fatalf("ordinary question after task deletion = %+v, error = %v", stillVisible, err)
	}
}
