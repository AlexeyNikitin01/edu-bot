package scheduler

import (
	"context"
	"testing"
	"time"
)

func TestWorkerStopsActiveTick(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan struct{}, 1)
	done := Start(ctx, time.Millisecond, func(ctx context.Context) error {
		started <- struct{}{}

		<-ctx.Done()

		return ctx.Err()
	}, func(error) { t.Error("отмена не должна считаться ошибкой") })

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("тик не начался")
	}

	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("тик не завершился")
	}
}
