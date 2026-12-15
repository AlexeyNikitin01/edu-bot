package postgres_test

import (
	"errors"
	"os"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/study"
)

func TestPracticeQueries(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	fixture, err := os.ReadFile("testdata/learning_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(fixture))
	exec(`INSERT INTO questions (id,question,tag_id,is_task) VALUES (204,'Вторая задача',102,true),(205,'Другая тема',101,true);
		INSERT INTO answers (question_id,answer,is_correct) VALUES (204,'Да',true),(205,'Нет',true);
		INSERT INTO users_questions (question_id,user_id,total_serial) VALUES (204,21,5),(205,21,0)`)
	store := postgres.NewPracticeStore(conn, nil)
	topics, err := store.Topics(ctx, 21)
	if err != nil || len(topics) != 2 {
		t.Fatalf("темы %+v, ошибка %v", topics, err)
	}
	first, err := store.Pick(ctx, 21, study.Topic{ID: 102}, 0)
	if err != nil || first.ID != 203 {
		t.Fatalf("первая %+v, ошибка %v", first, err)
	}
	next, err := store.Pick(ctx, 21, study.Topic{Name: "Практика"}, first.ID)
	if err != nil || next.ID != 204 {
		t.Fatalf("после пропуска %+v, ошибка %v", next, err)
	}
	exec("UPDATE tags SET is_pause=true WHERE id=102")
	if _, err = store.Pick(ctx, 21, study.Topic{ID: 102}, 0); !errors.Is(err, study.ErrNotFound) {
		t.Fatalf("пауза: %v", err)
	}
}
