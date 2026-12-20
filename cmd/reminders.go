package main

import (
	"context"
	"os/signal"
	"syscall"

	"bot/internal/adapters/sqlite"
	"bot/internal/adapters/telegram"
	"bot/internal/application/study"
	"bot/internal/config"
	"bot/internal/ports"

	"golang.org/x/time/rate"
)

func runStudyReminders(cfg *config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db := ConnectDB(ctx, cfg)
	defer db.Close()

	bot := ConnectBot(cfg.Token)
	queue := sqlite.NewStudyReminders(db)
	limiter := rate.NewLimiter(15, 1)
	done := make(chan error, 1)

	go func() {
		done <- study.SendDueReminders(ctx, queue, func(chatID int64) ports.ReminderOutcome {
			if err := limiter.Wait(ctx); err != nil {
				return ports.ReminderRetry
			}

			return telegram.SendStudyReminder(bot, chatID)
		})
	}()

	return <-done
}
