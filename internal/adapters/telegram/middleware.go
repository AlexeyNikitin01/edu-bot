package telegram

import (
	"context"

	"gopkg.in/telebot.v3"
)

// contextMiddleware добавляет стандартный context.Context к telebot.Context
func contextMiddleware(baseCtx context.Context) telebot.MiddlewareFunc {
	return func(next telebot.HandlerFunc) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			c.Set("ctx", baseCtx)

			return next(c)
		}
	}
}

// getContext извлекает context.Context из telebot.Context
func getContext(c telebot.Context) context.Context {
	if ctx, ok := c.Get("ctx").(context.Context); ok {
		return ctx
	}

	return context.Background()
}
