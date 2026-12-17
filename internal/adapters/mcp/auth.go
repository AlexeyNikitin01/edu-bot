package mcp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"

	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type Session struct {
	id     learner.ID
	access catalog.MCPAccess
}

func BindAccount(credentials []config.MCPCredential, digest [sha256.Size]byte) (learner.ID, error) {
	var id learner.ID

	for _, credential := range credentials {
		if subtle.ConstantTimeCompare(digest[:], credential.TokenDigest[:]) == 1 {
			id = credential.LearnerID
		}
	}

	if id <= 0 {
		return 0, catalog.ErrMCPUnauthorized
	}

	return id, nil
}

func OpenSession(ctx context.Context, id learner.ID, access catalog.MCPAccess) (Session, error) {
	if _, err := access.Scope(ctx, id); err != nil {
		return Session{}, err
	}

	return Session{id: id, access: access}, nil
}

func (s Session) scope(ctx context.Context) (ports.CRUDScope, error) {
	return s.access.Scope(ctx, s.id)
}
