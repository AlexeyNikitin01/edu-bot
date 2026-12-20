package ports

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"bot/internal/domain/learner"
)

const MCPOAuthScope = "edu:cards"
const MCPOAuthTelegramPrefix = "mcp_oauth_"

var ErrMCPOAuthGrant = errors.New("MCP OAuth grant is invalid")

type MCPOAuthFlow struct {
	Flow, Browser                     [sha256.Size]byte
	Client, Resource, Redirect, State string
	Challenge                         string
}

type MCPOAuthTokens struct {
	Access, Refresh [sha256.Size]byte
}

type MCPOAuthStore interface {
	Begin(context.Context, MCPOAuthFlow) error
	Confirm(context.Context, [sha256.Size]byte, [sha256.Size]byte, [sha256.Size]byte, [sha256.Size]byte) (string, string, error)
	Exchange(context.Context, [sha256.Size]byte, MCPOAuthFlow, MCPOAuthTokens) error
	Refresh(context.Context, [sha256.Size]byte, string, string, MCPOAuthTokens) error
	Authenticate(context.Context, [sha256.Size]byte, string, string) (learner.ID, error)
	PurgeExpired(context.Context) error
}

const MCPOAuthAccessTTL = time.Hour
