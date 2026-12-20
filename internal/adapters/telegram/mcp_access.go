package telegram

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

type mcpAccessTokens interface {
	Issue(context.Context, learner.ID) (string, error)
	Revoke(context.Context, learner.ID) error
}

func ConfigureMCPAccess(bot *telebot.Bot, endpoint string, tokens mcpAccessTokens) {
	private := func(action func(telebot.Context, context.Context, learner.ID) error) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			id, ok := privateLearner(c)
			if !ok {
				return c.Send("Управляйте ключом MCP в личном чате с ботом.")
			}

			ctx, cancel := context.WithTimeout(getContext(c), 5*time.Second)
			defer cancel()

			return action(c, ctx, id)
		}
	}

	bot.Handle("/mcp", private(func(c telebot.Context, ctx context.Context, id learner.ID) error {
		token, err := tokens.Issue(ctx, id)
		if err != nil {
			return c.Send("Не удалось выдать ключ MCP. Попробуйте позже.")
		}

		message := fmt.Sprintf("<b>Персональный доступ к MCP</b>\n\nАдрес: <code>%s</code>\nКлюч Bearer: <code>%s</code>\n\nКлюч действует %d дней. Команда /mcp заменяет текущий ключ, а /mcp_revoke отзывает его. Храните ключ в секрете.",
			html.EscapeString(endpoint), token, catalog.MCPTokenDays)

		return c.Send(message, telebot.ModeHTML)
	}))
	bot.Handle("/mcp_revoke", private(func(c telebot.Context, ctx context.Context, id learner.ID) error {
		if err := tokens.Revoke(ctx, id); err != nil {
			return c.Send("Не удалось отозвать доступ MCP. Попробуйте позже.")
		}

		return c.Send("Доступ MCP отозван, включая подключения из ChatGPT. Команда /mcp выдаст новый ручной ключ.")
	}))
}

type mcpOAuthBinder interface {
	Bind(context.Context, [sha256.Size]byte, [sha256.Size]byte, learner.ID) error
}

func MCPOAuthLogin(store mcpOAuthBinder) telebot.MiddlewareFunc {
	return func(next telebot.HandlerFunc) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			flow, ok := strings.CutPrefix(c.Data(), ports.MCPOAuthTelegramPrefix)
			if !ok {
				return next(c)
			}

			id, ok := privateLearner(c)
			if !ok {
				return c.Send("Подтвердите вход в личном чате с ботом.")
			}

			ctx, cancel := context.WithTimeout(getContext(c), 5*time.Second)
			defer cancel()

			code := rand.Text()
			err := store.Bind(ctx, sha256.Sum256([]byte(flow)), sha256.Sum256([]byte(code)), id)

			if errors.Is(err, ports.ErrMCPOAuthGrant) {
				return c.Send("Ссылка уже использована или больше не действует. Начните вход заново из ChatGPT.")
			}

			if err != nil {
				return c.Send("Вход в ChatGPT временно недоступен. Попробуйте открыть ссылку ещё раз.")
			}

			return c.Send("Код подключения к ChatGPT\n\n<code>"+code+"</code>\n\nВведите его на странице входа, которую открыли из ChatGPT.", telebot.ModeHTML)
		}
	}
}

func privateLearner(c telebot.Context) (learner.ID, bool) {
	chat, sender := c.Chat(), c.Sender()
	if chat == nil || sender == nil || chat.Type != telebot.ChatPrivate || chat.ID != sender.ID || sender.ID <= 0 {
		return 0, false
	}

	return learner.ID(sender.ID), true
}
