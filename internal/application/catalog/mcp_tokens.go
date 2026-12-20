package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"bot/internal/domain/learner"
)

const MCPTokenDays = 30

type mcpTokenStore interface {
	Save(context.Context, learner.ID, [sha256.Size]byte, time.Time) error
	Find(context.Context, [sha256.Size]byte, time.Time) (learner.ID, error)
	Revoke(context.Context, learner.ID) error
}

type MCPTokens struct {
	store mcpTokenStore
}

func NewMCPTokens(store mcpTokenStore) MCPTokens {
	return MCPTokens{store: store}
}

func (s MCPTokens) Issue(ctx context.Context, id learner.ID) (string, error) {
	if id <= 0 {
		return "", ErrMCPUnauthorized
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(key[:])
	expires := time.Now().Add(MCPTokenDays * 24 * time.Hour)
	if err := s.store.Save(ctx, id, sha256.Sum256([]byte(token)), expires); err != nil {
		return "", err
	}
	return token, nil
}

func (s MCPTokens) Authenticate(ctx context.Context, token string) (learner.ID, error) {
	var key [32]byte
	if len(token) != hex.EncodedLen(len(key)) {
		return 0, ErrMCPUnauthorized
	}
	if _, err := hex.Decode(key[:], []byte(token)); err != nil {
		return 0, ErrMCPUnauthorized
	}
	return s.store.Find(ctx, sha256.Sum256([]byte(token)), time.Now())
}

func (s MCPTokens) Revoke(ctx context.Context, id learner.ID) error {
	if id <= 0 {
		return ErrMCPUnauthorized
	}
	return s.store.Revoke(ctx, id)
}
