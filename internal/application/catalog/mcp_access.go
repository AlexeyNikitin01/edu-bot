package catalog

import (
	"context"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

var ErrMCPUnauthorized = errors.New("доступ к MCP не подтверждён")

type learnerFinder interface {
	Find(context.Context, learner.ID) (learner.Learner, bool, error)
}

type MCPAccess struct {
	learners learnerFinder
}

func NewMCPAccess(learners learnerFinder) MCPAccess {
	return MCPAccess{learners: learners}
}

func (a MCPAccess) Scope(ctx context.Context, id learner.ID) (ports.CRUDScope, error) {
	if id <= 0 {
		return ports.CRUDScope{}, ErrMCPUnauthorized
	}

	person, found, err := a.learners.Find(ctx, id)
	if err != nil {
		return ports.CRUDScope{}, err
	}

	if !found || person.ID() != id || person.Blocked() {
		return ports.CRUDScope{}, ErrMCPUnauthorized
	}

	return ports.CRUDScope{LearnerID: id}, nil
}
