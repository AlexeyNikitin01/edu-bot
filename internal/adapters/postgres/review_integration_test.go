package postgres_test

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"bot/internal/adapters/postgres"
	"bot/internal/domain/progress"
	"bot/internal/ports"
)

func TestReviewStore(t *testing.T) {
	ctx, db, conn, schema, exec := openCommitted(t)

	fixture, err := os.ReadFile("testdata/learning_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}

	exec(string(fixture))
	exec("UPDATE users_questions SET poll_id='exists',correct_answer=2 WHERE question_id=201 AND user_id=21")

	store := postgres.NewReviewStore(conn, nil)
	now := time.Now()

	card, err := store.DueCard(ctx, 21, now, 0)
	if err != nil || card.ID != 201 {
		t.Fatalf("карточка %+v, ошибка %v", card, err)
	}

	rate := func(s progress.State, correct bool) (progress.State, error) {
		return s.Rated(now, correct, func(n int) int { return n / 2 })
	}
	if _, err = store.Apply(ctx, 22, ports.Rating{PollID: "exists", Option: 2}, rate); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("чужой опрос принят: %v", err)
	}

	state, err := store.Apply(ctx, 21, ports.Rating{PollID: "exists", Option: 2}, rate)
	if err != nil || state.Series != 3 || state.Correct != 3 {
		t.Fatalf("опрос %+v: %v", state, err)
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			second, err := db.Conn(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			defer second.Close()

			if _, err = second.ExecContext(ctx, "SET search_path TO "+schema); err != nil {
				t.Error(err)
				return
			}

			if _, err = postgres.NewReviewStore(second, nil).Apply(ctx, 21, ports.Rating{QuestionID: 201, Correct: true}, rate); err != nil {
				t.Error(err)
			}
		})
	}

	wg.Wait()

	var correct, series int

	err = conn.QueryRowContext(ctx, "SELECT total_correct,total_serial FROM users_questions WHERE user_id=21 AND question_id=201").Scan(&correct, &series)
	if err != nil || correct != 5 || series != 5 {
		t.Fatalf("потеряны обновления: %d %d %v", correct, series, err)
	}

	exec("UPDATE tags SET is_pause=true WHERE id=101")

	if _, err = store.DueCard(ctx, 21, now, 0); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("пауза не учтена: %v", err)
	}
}
