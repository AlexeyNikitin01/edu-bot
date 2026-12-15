package redis

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"
	redisclient "github.com/redis/go-redis/v9"
)

func TestDraftCRUD(t *testing.T) {
	addr := os.Getenv("TG_BOT_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("укажите TG_BOT_TEST_REDIS_ADDR")
	}

	ctx := t.Context()
	client := redisclient.NewClient(&redisclient.Options{Addr: addr})
	id := learner.ID(time.Now().UnixNano())

	t.Cleanup(func() {
		_ = client.Del(context.Background(), draftKey(id), draftKey(id+1), draftKey(id+2)).Err()
		_ = client.Close()
	})

	repository := NewDraftRepository(client, time.Minute)
	f, missing, other := draftFilter(id), draftFilter(id+1), draftFilter(id+2)
	a := ports.Draft{Step: ports.TagStep, Tag: "первый"}
	b := ports.Draft{Step: ports.TitleStep, Tag: "второй"}
	opts := ports.Opts[ports.DraftOpts]{}
	empty := ports.Draft{}

	for _, check := range []struct {
		name string
		run  func() error
	}{
		{"Create", func() error { _, err := repository.Create(ctx, f, a, opts); return err }},
		{"Get", func() error {
			got, err := repository.Get(ctx, f, opts)
			if err == nil && got.Tag != a.Tag {
				t.Fatalf("черновик: %+v", got)
			}

			return err
		}},
		{"Update", func() error { _, err := repository.Update(ctx, f, b, opts); return err }},
		{"Put", func() error { _, err := repository.Put(ctx, f, a, opts); return err }},
		{"All", func() error {
			got, err := repository.All(ctx, f, opts)
			if err == nil && len(got) != 1 {
				t.Fatalf("выборка: %+v", got)
			}

			return err
		}},
	} {
		t.Run(check.name, func(t *testing.T) {
			if err := check.run(); err != nil {
				t.Fatal(err)
			}
		})
	}

	items := []ports.CRUDItem[ports.Draft, ports.DraftCriteria, ports.DraftOpts]{{Filter: f, Entity: b}, {Filter: missing, Entity: b}}
	if _, err := repository.UpdateMany(ctx, items); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("UpdateMany: %v", err)
	}

	if got, err := repository.Get(ctx, f, opts); err != nil || got.Tag != a.Tag {
		t.Fatalf("частичная запись: %+v %v", got, err)
	}

	if got, err := repository.PutMany(ctx, items); err != nil || len(got) != 2 {
		t.Fatalf("PutMany: %+v %v", got, err)
	}

	if got, err := repository.UpdateMany(ctx, items); err != nil || len(got) != 2 {
		t.Fatalf("UpdateMany: %+v %v", got, err)
	}

	if _, err := repository.PutMany(ctx, []ports.CRUDItem[ports.Draft, ports.DraftCriteria, ports.DraftOpts]{items[0], items[0]}); !errors.Is(err, ports.ErrCRUDConflict) {
		t.Fatalf("дубликат: %v", err)
	}

	if ttl := client.TTL(ctx, draftKey(id+1)).Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("TTL: %v", ttl)
	}

	if err := repository.Delete(ctx, f, empty, opts); err != nil {
		t.Fatal(err)
	}

	if result, err := repository.All(ctx, other, opts); err != nil || len(result) != 0 {
		t.Fatalf("пустая выборка: %+v %v", result, err)
	}
}
