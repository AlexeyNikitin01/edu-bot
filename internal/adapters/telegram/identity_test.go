package telegram

import (
	"context"
	"errors"
	"testing"

	"bot/internal/application/enrollment"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

type identityContext struct {
	telebot.Context
	sender  *telebot.User
	values  map[string]any
	message string
}

func (c *identityContext) Sender() *telebot.User     { return c.sender }
func (c *identityContext) Chat() *telebot.Chat       { return nil }
func (c *identityContext) Get(key string) any        { return c.values[key] }
func (c *identityContext) Set(key string, value any) { c.values[key] = value }
func (c *identityContext) Send(what any, _ ...any) error {
	c.message = what.(string)
	return nil
}
func (c *identityContext) Reply(what any, _ ...any) error { return c.Send(what) }

type identifierFunc func(context.Context, ports.Registration) (learner.Learner, error)

func (f identifierFunc) Identify(ctx context.Context, data ports.Registration) (learner.Learner, error) {
	return f(ctx, data)
}

func TestIdentityMiddleware(t *testing.T) {
	for _, tt := range []struct {
		name    string
		sender  *telebot.User
		failure error
		reply   string
		next    bool
	}{
		{"старый опрос без чата", &telebot.User{ID: 21}, nil, "", true},
		{"блокировка", &telebot.User{ID: 21}, enrollment.ErrBlocked, "Доступ к боту отключён.", false},
		{"новый учащийся без чата", &telebot.User{ID: 21}, enrollment.ErrChatRequired, "Откройте личный чат с ботом и отправьте /start.", false},
		{"внутренняя ошибка", &telebot.User{ID: 21}, errors.New("private error"), "Не получилось загрузить ваш профиль. Попробуйте снова чуть позже.", false},
		{"событие без отправителя", nil, nil, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			bot := &identityContext{sender: tt.sender, values: map[string]any{"ctx": ctx}}
			observed, next := false, false
			observe := func(got context.Context, call func(context.Context) error) error {
				observed = true

				if got != ctx {
					t.Fatal("не передан контекст события")
				}

				return call(got)
			}
			service := identifierFunc(func(got context.Context, data ports.Registration) (learner.Learner, error) {
				if got != ctx || data.ID != 21 || data.ChatID != 0 {
					t.Fatal("неверные входные данные")
				}

				if tt.failure != nil {
					return learner.Learner{}, tt.failure
				}

				return learner.Restore(21, false)
			})

			err := Identity(context.Background(), service, observe)(func(c telebot.Context) error {
				next = true

				if user, ok := c.Get("user").(learner.Learner); !ok || user.ID() != 21 {
					t.Fatal("обработчик не получил идентификатор")
				}

				return nil
			})(bot)
			if err != nil || next != tt.next || observed != (tt.sender != nil) || bot.message != tt.reply {
				t.Fatalf("обработчик %v, наблюдение %v, ответ %q, ошибка %v", next, observed, bot.message, err)
			}
		})
	}
}
