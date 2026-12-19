package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bot/internal/adapters/postgres"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

func TestTagCRUDLock(t *testing.T) {
	ctx, db, holder, schema, exec := openCommitted(t)
	seedCRUD(exec)

	concurrent := scopedCRUDConn(t, ctx, db, schema)
	first := crudFilter(21, ports.TagCriteria{ID: 1})
	second := crudFilter(21, ports.TagCriteria{ID: 2})
	opts := ports.Opts[ports.TagOpts]{Entity: ports.TagOpts{TogglePaused: true}, Repository: ports.RepositoryOpts{LockForUpdate: true}}

	for _, tt := range []struct {
		name   string
		commit bool
		want   bool
	}{
		{"фиксация", true, false}, {"откат", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			exec("UPDATE tags SET is_pause=false WHERE id=1")

			waiter := scopedCRUDConn(t, ctx, db, schema)

			tx, err := holder.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()

			if _, err = tx.ExecContext(ctx, "UPDATE tags SET is_pause=true WHERE id=1"); err != nil {
				t.Fatal(err)
			}

			delayed, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
			defer cancel()

			if _, err = postgres.NewTagCRUD(waiter).Update(delayed, first, tag.TopicState{}, opts); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("ожидание: %v", err)
			}

			independent, stop := context.WithTimeout(ctx, 2*time.Second)
			defer stop()

			if _, err = postgres.NewTagCRUD(concurrent).Update(independent, second, tag.TopicState{}, opts); err != nil {
				t.Fatalf("другая строка: %v", err)
			}

			if tt.commit {
				err = tx.Commit()
			} else {
				err = tx.Rollback()
			}

			if err != nil && !errors.Is(err, sql.ErrTxDone) {
				t.Fatal(err)
			}

			retry := scopedCRUDConn(t, ctx, db, schema)

			actual, err := postgres.NewTagCRUD(retry).Update(ctx, first, tag.TopicState{}, opts)
			if err != nil || actual.Paused != tt.want {
				t.Fatalf("состояние после освобождения: %+v %v", actual, err)
			}
		})
	}
}
