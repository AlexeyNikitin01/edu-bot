package postgres_test

import (
	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"errors"
	"os"
	"testing"
)

func TestCatalogScopeAndPagination(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	fixture, err := os.ReadFile("testdata/learning_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(fixture))
	c := postgres.NewCatalogStore(conn, nil)
	p, err := c.Questions(ctx, 21, "Основы Go", 0)
	if err != nil || p.Total != 2 || len(p.Entries) != 2 || p.Entries[0].ID != 202 {
		t.Fatalf("страница %+v, ошибка %v", p, err)
	}
	empty, err := c.Questions(ctx, 21, "Основы Go", 3)
	if err != nil || empty.Total != 2 || len(empty.Entries) != 0 {
		t.Fatalf("пустая страница %+v, ошибка %v", empty, err)
	}
	if _, err = c.Question(ctx, 22, 202); !errors.Is(err, catalog.ErrMissing) {
		t.Fatalf("чужой вопрос доступен: %v", err)
	}
	if err = c.ChangeTag(ctx, 21, 101, func(t *tag.Topic) error { return t.SetPaused(true) }); err != nil {
		t.Fatal(err)
	}
	other, err := c.Tag(ctx, 22, 101)
	if err != nil || !other.Paused {
		t.Fatalf("общий тег %+v, ошибка %v", other, err)
	}
	q, err := c.Question(ctx, 21, 201)
	if err != nil {
		t.Fatal(err)
	}
	answer := q.State.Answers[0].ID
	if err = c.ChangeQuestion(ctx, 21, 201, "", func(q *question.Aggregate, _ int64) error { return q.EditAnswer(answer, "Изменено") }); err != nil {
		t.Fatal(err)
	}
	q, err = c.Question(ctx, 22, 201)
	if err != nil || q.State.Answers[0].Text != "Изменено" {
		t.Fatalf("редактирование %+v, ошибка %v", q, err)
	}
	if err = c.DeleteTagQuestions(ctx, 21, "Основы Go"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Question(ctx, 22, 201); err != nil {
		t.Fatalf("удалена чужая связь: %v", err)
	}
	if err = c.ChangeQuestion(ctx, 22, 201, "", func(q *question.Aggregate, _ int64) error { q.Delete(); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Question(ctx, 22, 201); !errors.Is(err, catalog.ErrMissing) {
		t.Fatalf("вопрос остался после удаления: %v", err)
	}
}
