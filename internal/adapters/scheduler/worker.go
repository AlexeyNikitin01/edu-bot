package scheduler

import (
	"context"
	"time"
)

func Start(ctx context.Context, interval time.Duration, tick func(context.Context) error, onError func(error)) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)

		timer := time.NewTicker(interval)
		defer timer.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				if ctx.Err() != nil {
					return
				}

				if err := tick(ctx); err != nil && ctx.Err() == nil {
					onError(err)
				}
			}
		}
	}()

	return done
}
