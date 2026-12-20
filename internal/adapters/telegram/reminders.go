package telegram

import (
	"context"
	"errors"
	"time"

	"bot/internal/adapters/telegram/menu"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

type reminderSettings interface {
	Enabled(context.Context, learner.ID) (bool, error)
	SetEnabled(context.Context, learner.ID, bool) error
}

const (
	enableReminders  = "study_reminders_on"
	disableReminders = "study_reminders_off"
)

func ConfigureReminders(bot *telebot.Bot, store reminderSettings) {
	settings := reminderCommand(store, nil)
	bot.Handle("/reminders", settings)
	bot.Handle("/disable_mail", reminderCommand(store, new(false)))
	bot.Handle("/enable_mail", reminderCommand(store, new(true)))
	bot.Handle(menu.StudyReminders, settings)
	bot.Handle(&telebot.InlineButton{Unique: enableReminders}, changeReminders(store, true))
	bot.Handle(&telebot.InlineButton{Unique: disableReminders}, changeReminders(store, false))
}

func reminderCommand(store reminderSettings, setEnabled *bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		id, private := privateLearner(c)
		if !private {
			return c.Send("Откройте настройки напоминаний в личном чате с ботом.")
		}

		ctx, cancel := context.WithTimeout(getContext(c), 5*time.Second)
		defer cancel()

		var (
			enabled bool
			err     error
		)

		if setEnabled == nil {
			enabled, err = store.Enabled(ctx, id)
		} else {
			enabled = *setEnabled
			err = store.SetEnabled(ctx, id, enabled)
		}

		if err != nil {
			return c.Send("Не удалось обработать настройку напоминаний. Попробуйте позже.")
		}

		text, markup := reminderStatus(enabled)

		return c.Send(text, markup)
	}
}

func changeReminders(store reminderSettings, enabled bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		id, private := privateLearner(c)
		if !private {
			return c.Respond(&telebot.CallbackResponse{Text: "Настройки доступны в личном чате с ботом.", ShowAlert: true})
		}

		ctx, cancel := context.WithTimeout(getContext(c), 5*time.Second)
		defer cancel()

		if err := store.SetEnabled(ctx, id, enabled); err != nil {
			return c.Respond(&telebot.CallbackResponse{Text: "Не удалось сохранить настройку. Попробуйте позже.", ShowAlert: true})
		}

		text, markup := reminderStatus(enabled)

		if err := c.Respond(); err != nil {
			return err
		}

		if err := c.Edit(text, markup); err != nil && !errors.Is(err, telebot.ErrMessageNotModified) {
			return err
		}

		return nil
	}
}

func reminderStatus(enabled bool) (string, *telebot.ReplyMarkup) {
	if enabled {
		return "Напоминания о занятиях включены.", reminderButton(true)
	}

	return "Напоминания о занятиях выключены.", reminderButton(false)
}

func reminderButton(enabled bool) *telebot.ReplyMarkup {
	markup := &telebot.ReplyMarkup{}
	button := markup.Data("Включить напоминания", enableReminders)

	if enabled {
		button = markup.Data("Отключить напоминания", disableReminders)
	}

	markup.Inline(markup.Row(button))

	return markup
}

func SendStudyReminder(bot *telebot.Bot, chat int64) ports.ReminderOutcome {
	_, err := bot.Send(telebot.ChatID(chat), "Пора позаниматься 📚\nОткройте меню бота, чтобы повторить вопрос или решить задачу.", reminderButton(true))

	switch {
	case err == nil:
		return ports.ReminderSent
	case errors.Is(err, telebot.ErrBlockedByUser), errors.Is(err, telebot.ErrChatNotFound), errors.Is(err, telebot.ErrUserIsDeactivated):
		return ports.ReminderUnavailable
	default:
		return ports.ReminderRetry
	}
}
