package telegram

import (
	"context"
	"strings"
	"testing"

	"bot/internal/domain/learner"

	"gopkg.in/telebot.v4"
)

type testReminderSettings struct {
	learner learner.ID
	on      bool
}

func (s *testReminderSettings) Enabled(context.Context, learner.ID) (bool, error) {
	return s.on, nil
}

func (s *testReminderSettings) SetEnabled(_ context.Context, id learner.ID, enabled bool) error {
	s.learner, s.on = id, enabled
	return nil
}

func TestReminderCommands(t *testing.T) {
	bot, err := telebot.NewBot(telebot.Settings{Offline: true})
	if err != nil {
		t.Fatal(err)
	}

	store := &testReminderSettings{on: true}
	ConfigureReminders(bot, store)

	ctx := &mcpAccessContext{
		identityContext: identityContext{sender: &telebot.User{ID: 34}},
		chat:            &telebot.Chat{ID: -10, Type: telebot.ChatGroup},
	}
	if err := bot.Trigger("/disable_mail", ctx); err != nil || !store.on {
		t.Fatalf("group could change reminders: %v", err)
	}

	ctx.chat = &telebot.Chat{ID: 34, Type: telebot.ChatPrivate}
	if err := bot.Trigger("/disable_mail", ctx); err != nil || store.on || store.learner != 34 ||
		!strings.Contains(ctx.message, "выключены") {
		t.Fatalf("private disable command failed: %v", err)
	}

	if err := bot.Trigger("/enable_mail", ctx); err != nil || !store.on || !strings.Contains(ctx.message, "включены") {
		t.Fatalf("private enable command failed: %v", err)
	}
}
