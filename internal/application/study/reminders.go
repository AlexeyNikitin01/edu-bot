package study

import (
	"context"
	"fmt"

	"bot/internal/ports"
)

func SendDueReminders(ctx context.Context, queue ports.StudyReminderQueue, send func(int64) ports.ReminderOutcome) error {
	failed := 0

	for {
		reminder, found, err := queue.Claim(ctx)
		if err != nil {
			return fmt.Errorf("получить очередь напоминаний: %w", err)
		}

		if !found {
			if failed > 0 {
				return fmt.Errorf("отложено до следующего запуска: %d напоминаний", failed)
			}

			return nil
		}

		outcome := send(reminder.ChatID)
		if outcome == ports.ReminderRetry {
			failed++
		}

		if err := queue.Complete(ctx, reminder, outcome); err != nil {
			return fmt.Errorf("сохранить результат напоминания: %w", err)
		}
	}
}
