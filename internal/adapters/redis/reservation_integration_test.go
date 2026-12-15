package redis

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"

	redisclient "github.com/redis/go-redis/v9"
)

func TestReservationOwnership(t *testing.T) {
	addr := os.Getenv("TG_BOT_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("укажите TG_BOT_TEST_REDIS_ADDR")
	}

	client := redisclient.NewClient(&redisclient.Options{Addr: addr})

	t.Cleanup(func() { _ = client.Close() })

	id := learner.ID(time.Now().UnixNano())

	t.Cleanup(func() { _ = client.Del(context.Background(), waitingKey(id), ownerKey(id)).Err() })

	store := NewReservations(client, time.Minute, nil)

	var (
		wg  sync.WaitGroup
		won atomic.Int32
	)

	for _, token := range []string{"first", "second"} {
		wg.Go(func() {
			ok, err := store.Acquire(t.Context(), id, ports.Claim{QuestionID: 7, Owner: token})
			if err != nil {
				t.Error(err)
			}

			if ok {
				won.Add(1)
			}
		})
	}

	wg.Wait()

	current, err := store.Current(t.Context(), id)
	if won.Load() != 1 || err != nil || current.QuestionID != 7 {
		t.Fatalf("резерв %+v, победителей %d, ошибка %v", current, won.Load(), err)
	}

	if waiting, err := client.Get(t.Context(), waitingKey(id)).Bool(); err != nil || !waiting {
		t.Fatalf("прежняя версия не может прочитать флаг ожидания: %v %v", waiting, err)
	}

	if err = store.Release(t.Context(), id, ports.Claim{QuestionID: 7, Owner: "other"}); err != nil {
		t.Fatal(err)
	}

	if got, _ := store.Current(t.Context(), id); got != current {
		t.Fatal("чужой резерв освобождён")
	}

	if err = store.Release(t.Context(), id, current); err != nil {
		t.Fatal(err)
	}

	if got, _ := store.Current(t.Context(), id); got.Owner != "" {
		t.Fatal("резерв не удалён")
	}

	if err = client.Set(t.Context(), waitingKey(id), true, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}

	if ok, err := store.Acquire(t.Context(), id, ports.Claim{QuestionID: 8, Owner: "new"}); ok || err != nil {
		t.Fatalf("старый резерв перезаписан: %v %v", ok, err)
	}
}
