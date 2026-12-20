package config

import (
	"strings"
	"testing"
)

func TestLoadMCPOAuth(t *testing.T) {
	t.Setenv("MCP_OAUTH_CLIENT_ID", "")
	t.Setenv("MCP_OAUTH_CLIENT_SECRET", "")
	t.Setenv("MCP_OAUTH_REDIRECT_URI", "")
	t.Setenv("MCP_OAUTH_BOT_USERNAME", "")

	if cfg, err := LoadMCPOAuth(); cfg != (MCPOAuth{}) || err != nil {
		t.Fatal("empty OAuth settings must leave manual bearer mode available")
	}

	t.Setenv("MCP_OAUTH_CLIENT_ID", "edu-chatgpt")

	if _, err := LoadMCPOAuth(); err == nil {
		t.Fatal("partially configured OAuth must fail")
	}

	t.Setenv("MCP_OAUTH_CLIENT_SECRET", strings.Repeat("x", 32))
	t.Setenv("MCP_OAUTH_BOT_USERNAME", "@ExampleBot")

	for _, invalid := range []string{
		"http://chatgpt.com/connector_platform_oauth_redirect",
		"https://chatgpt.com.example.org/connector_platform_oauth_redirect",
		"https://chatgpt.com/connector_platform_oauth_redirect?next=https://example.org",
	} {
		t.Setenv("MCP_OAUTH_REDIRECT_URI", invalid)

		if _, err := LoadMCPOAuth(); err == nil {
			t.Errorf("accepted untrusted callback %q", invalid)
		}
	}

	for _, valid := range []string{
		"https://chatgpt.com/connector_platform_oauth_redirect",
		"https://chatgpt.com/connector/oauth/callback_123",
	} {
		t.Setenv("MCP_OAUTH_REDIRECT_URI", valid)

		if cfg, err := LoadMCPOAuth(); err != nil || cfg.RedirectURI != valid || cfg.BotUsername != "ExampleBot" {
			t.Errorf("valid ChatGPT OAuth settings were rejected: %v", err)
		}
	}
}
