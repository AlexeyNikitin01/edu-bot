package telegram

import (
	"context"
	"errors"

	"bot/internal/application/enrollment"
	"bot/internal/domain/learner"
	"gopkg.in/telebot.v3"
)

type Identifier interface {
	Identify(context.Context, enrollment.Registration) (learner.Learner, error)
}

func Identity(base context.Context, service Identifier, observe func(context.Context, func(context.Context) error) error) telebot.MiddlewareFunc {
	return func(next telebot.HandlerFunc) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			sender := c.Sender()
			if sender == nil {
				return nil
			}
			data := enrollment.Registration{ID: learner.ID(sender.ID), Name: sender.FirstName}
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
				return c.Send("ВЫ ЗАБЛОКИРОВАНЫ!")
			case errors.Is(err, enrollment.ErrChatRequired):
				return c.Reply("Произошла ошибка при авторизации: пустой чат")
			case errors.Is(err, enrollment.ErrRegistration):
				return c.Reply("Произошла ошибка при авторизации: невозможно создать или обновить пользователя")
			case err != nil:
				return c.Reply("Произошла ошибка при авторизации: невозможно получить пользователя")
			}
			c.Set("user", person)
			return next(c)
		}
	}
}
