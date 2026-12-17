package telemetry

import (
	"context"

	"bot/internal/ports"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type CRUDResource uint8

const (
	CRUDTag CRUDResource = iota + 1
	CRUDDraft
	CRUDQuestion
)

func (resource CRUDResource) name() string {
	switch resource {
	case CRUDTag:
		return "postgres.tag"
	case CRUDDraft:
		return "redis.draft"
	case CRUDQuestion:
		return "postgres.question"
	default:
		return "crud"
	}
}

func (r *Recorder) WrapCRUD[E, C, O any](next ports.CRUD[E, C, O], resource CRUDResource) ports.CRUD[E, C, O] {
	return observedCRUD[E, C, O]{recorder: r, next: next, resource: resource.name()}
}

type observedCRUD[E, C, O any] struct {
	recorder *Recorder
	next     ports.CRUD[E, C, O]
	resource string
}

func observeCRUD[T any](ctx context.Context, recorder *Recorder, name string, source string, call func(context.Context) (T, error)) (T, error) {
	var result T

	err := recorder.observe(ctx, name, func(ctx context.Context) error {
		if source != "" {
			trace.SpanFromContext(ctx).SetAttributes(attribute.String("crud.source", source))
		}

		var err error

		result, err = call(ctx)

		return err
	})

	return result, err
}

func sourceName(source ports.CRUDSource) string {
	switch source {
	case ports.CRUDSourceCatalog:
		return "catalog"
	case ports.CRUDSourceDraft:
		return "draft"
	case ports.CRUDSourceMCP:
		return "mcp"
	default:
		return ""
	}
}

func batchSource[E, C, O any](items []ports.CRUDItem[E, C, O]) string {
	if len(items) == 0 {
		return ""
	}

	first := items[0].Opts.Decorator.Source
	for _, item := range items[1:] {
		if item.Opts.Decorator.Source != first {
			return "mixed"
		}
	}

	return sourceName(first)
}

func (o observedCRUD[E, C, O]) Get(ctx context.Context, filter ports.Filter[C], opts ports.Opts[O]) (E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".get", sourceName(opts.Decorator.Source), func(ctx context.Context) (E, error) {
		return o.next.Get(ctx, filter, opts)
	})
}

func (o observedCRUD[E, C, O]) Create(ctx context.Context, filter ports.Filter[C], entity E, opts ports.Opts[O]) (E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".create", sourceName(opts.Decorator.Source), func(ctx context.Context) (E, error) {
		return o.next.Create(ctx, filter, entity, opts)
	})
}

func (o observedCRUD[E, C, O]) Update(ctx context.Context, filter ports.Filter[C], entity E, opts ports.Opts[O]) (E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".update", sourceName(opts.Decorator.Source), func(ctx context.Context) (E, error) {
		return o.next.Update(ctx, filter, entity, opts)
	})
}

func (o observedCRUD[E, C, O]) Put(ctx context.Context, filter ports.Filter[C], entity E, opts ports.Opts[O]) (E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".put", sourceName(opts.Decorator.Source), func(ctx context.Context) (E, error) {
		return o.next.Put(ctx, filter, entity, opts)
	})
}

func (o observedCRUD[E, C, O]) All(ctx context.Context, filter ports.Filter[C], opts ports.Opts[O]) ([]E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".all", sourceName(opts.Decorator.Source), func(ctx context.Context) ([]E, error) {
		return o.next.All(ctx, filter, opts)
	})
}

func (o observedCRUD[E, C, O]) UpdateMany(ctx context.Context, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".update_many", batchSource(items), func(ctx context.Context) ([]E, error) {
		return o.next.UpdateMany(ctx, items)
	})
}

func (o observedCRUD[E, C, O]) PutMany(ctx context.Context, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	return observeCRUD(ctx, o.recorder, o.resource+".put_many", batchSource(items), func(ctx context.Context) ([]E, error) {
		return o.next.PutMany(ctx, items)
	})
}

func (o observedCRUD[E, C, O]) Delete(ctx context.Context, filter ports.Filter[C], entity E, opts ports.Opts[O]) error {
	_, err := observeCRUD(ctx, o.recorder, o.resource+".delete", sourceName(opts.Decorator.Source), func(ctx context.Context) (struct{}, error) {
		return struct{}{}, o.next.Delete(ctx, filter, entity, opts)
	})

	return err
}
