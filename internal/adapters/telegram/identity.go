package telegram

import (
	"context"
	"errors"

	"bot/internal/application/enrollment"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

func Identity(base context.Context, service ports.Identifier, observe func(context.Context, func(context.Context) error) error) telebot.MiddlewareFunc {
	return func(next telebot.HandlerFunc) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			sender := c.Sender()
			if sender == nil {
				return nil
			}

			data := ports.Registration{ID: learner.ID(sender.ID), Name: sender.FirstName}
			if chat := c.Chat(); chat != nil {
				data.ChatID = chat.ID
			}

			ctx, ok := c.Get("ctx").(context.Context)
			if !ok {
				ctx = base
			}

			var person learner.Learner

			err := observe(ctx, func(ctx context.Context) error {
				var err error

				person, err = service.Identify(ctx, data)

				return err
			})
			switch {
			case errors.Is(err, enrollment.ErrBlocked):
				return c.Send("Доступ к боту отключён.")
			case errors.Is(err, enrollment.ErrChatRequired):
				return c.Reply("Откройте личный чат с ботом и отправьте /start.")
			case errors.Is(err, enrollment.ErrRegistration):
				return c.Reply("Не получилось сохранить ваш профиль. Попробуйте открыть меню через /start позже.")
			case err != nil:
				return c.Reply("Не получилось загрузить ваш профиль. Попробуйте снова чуть позже.")
			}

			c.Set("user", person)

			return next(c)
		}
	}
}
