package telegram

import (
	"context"
	"crypto/sha256"
	"regexp"
	"strings"
	"testing"

	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

type mcpAccessContext struct {
	identityContext
	chat *telebot.Chat
	data string
}

func (c *mcpAccessContext) Chat() *telebot.Chat { return c.chat }
func (c *mcpAccessContext) Data() string        { return c.data }

type testMCPTokens struct {
	issued, revoked learner.ID
}

func (s *testMCPTokens) Issue(_ context.Context, id learner.ID) (string, error) {
	s.issued = id
	return strings.Repeat("a", 64), nil
}

func (s *testMCPTokens) Revoke(_ context.Context, id learner.ID) error {
	s.revoked = id
	return nil
}

func TestMCPAccessCommands(t *testing.T) {
	bot, err := telebot.NewBot(telebot.Settings{Offline: true})
	if err != nil {
		t.Fatal(err)
	}

	tokens := &testMCPTokens{}
	ConfigureMCPAccess(bot, "https://edu.example/mcp", tokens)

	c := &mcpAccessContext{
		identityContext: identityContext{sender: &telebot.User{ID: 34}},
		chat:            &telebot.Chat{ID: -10, Type: telebot.ChatGroup},
	}
	for _, cmd := range []string{"/mcp", "/mcp_revoke"} {
		if err := bot.Trigger(cmd, c); err != nil {
			t.Fatal(err)
		}

		if tokens.issued != 0 || tokens.revoked != 0 || !strings.Contains(c.message, "личном чате") {
			t.Fatalf("%s allowed in a group", cmd)
		}
	}

	c.chat = &telebot.Chat{ID: 34, Type: telebot.ChatPrivate}
	if err := bot.Trigger("/mcp", c); err != nil {
		t.Fatal(err)
	}

	if tokens.issued != 34 || !strings.Contains(c.message, strings.Repeat("a", 64)) {
		t.Fatal("the private chat did not receive its own bearer token")
	}

	if err := bot.Trigger("/mcp_revoke", c); err != nil {
		t.Fatal(err)
	}

	if tokens.revoked != 34 {
		t.Fatal("the private chat did not revoke its own token")
	}
}

type mcpOAuthTestBinder struct {
	id             learner.ID
	flow, approval [sha256.Size]byte
}

func (b *mcpOAuthTestBinder) Bind(_ context.Context, flow, approval [sha256.Size]byte, id learner.ID) error {
	b.id, b.flow, b.approval = id, flow, approval
	return nil
}

func TestMCPOAuthStartUsesPrivateTelegramSender(t *testing.T) {
	binder := &mcpOAuthTestBinder{}
	handler := MCPOAuthLogin(binder)(func(c telebot.Context) error { return c.Send("Обычное меню") })

	c := &mcpAccessContext{
		identityContext: identityContext{sender: &telebot.User{ID: 34}},
		chat:            &telebot.Chat{ID: 34, Type: telebot.ChatPrivate},
	}
	if err := handler(c); err != nil || c.message != "Обычное меню" {
		t.Fatalf("ordinary start: %s (%v)", c.message, err)
	}

	c.data = ports.MCPOAuthTelegramPrefix + "login-handle"

	c.chat = &telebot.Chat{ID: -10, Type: telebot.ChatGroup}
	if err := handler(c); err != nil || binder.id != 0 || !strings.Contains(c.message, "личном чате") {
		t.Fatalf("group start: %s (%v)", c.message, err)
	}

	c.chat = &telebot.Chat{ID: 34, Type: telebot.ChatPrivate}
	if err := handler(c); err != nil {
		t.Fatal(err)
	}

	code := regexp.MustCompile(`<code>([^<]+)</code>`).FindStringSubmatch(c.message)
	if len(code) != 2 || binder.id != 34 || binder.flow != sha256.Sum256([]byte("login-handle")) ||
		binder.approval != sha256.Sum256([]byte(code[1])) {
		t.Fatal("the private Telegram sender did not receive the code bound to the login")
	}
}
