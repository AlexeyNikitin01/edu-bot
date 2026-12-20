package config

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type MCPOAuth struct {
	ClientID, ClientSecret, RedirectURI, BotUsername string
}

var telegramUsername = regexp.MustCompile(`^[A-Za-z0-9_]{5,32}$`)
var chatGPTCallback = regexp.MustCompile(`^/connector/oauth/[A-Za-z0-9_-]+$`)

func LoadMCPOAuth() (MCPOAuth, error) {
	cfg := MCPOAuth{
		ClientID:     os.Getenv("MCP_OAUTH_CLIENT_ID"),
		ClientSecret: os.Getenv("MCP_OAUTH_CLIENT_SECRET"),
		RedirectURI:  os.Getenv("MCP_OAUTH_REDIRECT_URI"),
		BotUsername:  strings.TrimPrefix(os.Getenv("MCP_OAUTH_BOT_USERNAME"), "@"),
	}
	if cfg == (MCPOAuth{}) {
		return cfg, nil
	}

	if cfg.ClientID == "" || len(cfg.ClientSecret) < 32 || !telegramUsername.MatchString(cfg.BotUsername) ||
		!validChatGPTCallback(cfg.RedirectURI) {
		return MCPOAuth{}, errors.New("задайте MCP_OAUTH_CLIENT_ID, MCP_OAUTH_CLIENT_SECRET (от 32 символов), MCP_OAUTH_REDIRECT_URI (callback ChatGPT) и MCP_OAUTH_BOT_USERNAME")
	}

	return cfg, nil
}

func validChatGPTCallback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "chatgpt.com" || raw != "https://chatgpt.com"+u.Path {
		return false
	}

	return u.Path == "/connector_platform_oauth_redirect" || chatGPTCallback.MatchString(u.Path)
}
