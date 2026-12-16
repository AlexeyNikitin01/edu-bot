package ports

import (
	"context"

	"bot/internal/domain/learner"
)

type CRUD[E, C, O any] interface {
	Get(context.Context, Filter[C], Opts[O]) (E, error)
	Create(context.Context, Filter[C], E, Opts[O]) (E, error)
	Update(context.Context, Filter[C], E, Opts[O]) (E, error)
	Put(context.Context, Filter[C], E, Opts[O]) (E, error)
	Delete(context.Context, Filter[C], E, Opts[O]) error
	All(context.Context, Filter[C], Opts[O]) ([]E, error)
	UpdateMany(context.Context, []CRUDItem[E, C, O]) ([]E, error)
	PutMany(context.Context, []CRUDItem[E, C, O]) ([]E, error)
}

type CRUDScope struct {
	LearnerID learner.ID
}

type Filter[C any] struct {
	Scope    CRUDScope
	Criteria C
}

type Opts[O any] struct {
	Entity     O
	Repository RepositoryOpts
	Decorator  DecoratorOpts
}

type RepositoryOpts struct {
	LockForUpdate bool
}

type CRUDSource uint8

const (
	CRUDSourceDefault CRUDSource = iota
	CRUDSourceCatalog
	CRUDSourceDraft
	CRUDSourceMCP
)

type DecoratorOpts struct {
	Source CRUDSource
}

type CRUDItem[E, C, O any] struct {
	Filter Filter[C]
	Entity E
	Opts   Opts[O]
}
