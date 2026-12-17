package telemetry

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"bot/internal/ports"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type crudProbe[E, C, O any] struct {
	entity E
	one    func(context.Context, string, ports.Filter[C], E, ports.Opts[O]) error
	many   func(context.Context, string, []ports.CRUDItem[E, C, O]) error
}

func (p crudProbe[E, C, O]) Get(ctx context.Context, f ports.Filter[C], o ports.Opts[O]) (E, error) {
	return p.entity, p.one(ctx, "Get", f, p.entity, o)
}
func (p crudProbe[E, C, O]) Create(ctx context.Context, f ports.Filter[C], entity E, o ports.Opts[O]) (E, error) {
	return entity, p.one(ctx, "Create", f, entity, o)
}
func (p crudProbe[E, C, O]) Update(ctx context.Context, f ports.Filter[C], entity E, o ports.Opts[O]) (E, error) {
	return entity, p.one(ctx, "Update", f, entity, o)
}
func (p crudProbe[E, C, O]) Put(ctx context.Context, f ports.Filter[C], entity E, o ports.Opts[O]) (E, error) {
	return entity, p.one(ctx, "Put", f, entity, o)
}
func (p crudProbe[E, C, O]) All(ctx context.Context, f ports.Filter[C], o ports.Opts[O]) ([]E, error) {
	return []E{p.entity}, p.one(ctx, "All", f, p.entity, o)
}
func (p crudProbe[E, C, O]) Delete(ctx context.Context, f ports.Filter[C], entity E, o ports.Opts[O]) error {
	return p.one(ctx, "Delete", f, entity, o)
}
func (p crudProbe[E, C, O]) UpdateMany(ctx context.Context, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	return []E{items[0].Entity, items[1].Entity}, p.many(ctx, "UpdateMany", items)
}
func (p crudProbe[E, C, O]) PutMany(ctx context.Context, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	return []E{items[0].Entity, items[1].Entity}, p.many(ctx, "PutMany", items)
}

func runCRUDDecorator[E, C, O any](t *testing.T, resource CRUDResource, entity E, criteria C, entityOpts O, source ports.CRUDSource, sourceLabel string) {
	t.Helper()

	mem := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(mem))

	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	tracer := provider.Tracer("crud")
	recorder := NewRecorder(tracer)

	ctx, parent := tracer.Start(t.Context(), "parent")
	defer parent.End()

	filter := ports.Filter[C]{Scope: ports.CRUDScope{LearnerID: 151}, Criteria: criteria}
	opts := ports.Opts[O]{Entity: entityOpts, Repository: ports.RepositoryOpts{LockForUpdate: true}, Decorator: ports.DecoratorOpts{Source: source}}
	items := []ports.CRUDItem[E, C, O]{{Filter: filter, Entity: entity, Opts: opts}, {Filter: filter, Entity: entity}}
	observedOperations := make([]string, 0, 8)
	sentinel := fmt.Errorf("контроль: %w", ports.ErrCRUDNotFound)

	validateContext := func(callCtx context.Context) {
		t.Helper()

		sc := trace.SpanContextFromContext(callCtx)
		if !sc.IsValid() || sc.TraceID() != parent.SpanContext().TraceID() || sc.SpanID() == parent.SpanContext().SpanID() {
			t.Fatalf("контекст: %v", sc)
		}
	}
	probe := crudProbe[E, C, O]{
		entity: entity,
		one: func(callCtx context.Context, op string, f ports.Filter[C], e E, o ports.Opts[O]) error {
			validateContext(callCtx)

			if !reflect.DeepEqual(f, filter) || !reflect.DeepEqual(e, entity) || !reflect.DeepEqual(o, opts) {
				t.Fatalf("изменились аргументы %s", op)
			}

			observedOperations = append(observedOperations, op)
			if op == "Get" {
				return sentinel
			}

			return nil
		},
		many: func(callCtx context.Context, op string, got []ports.CRUDItem[E, C, O]) error {
			validateContext(callCtx)

			if !reflect.DeepEqual(got, items) {
				t.Fatalf("изменился пакет %s", op)
			}

			observedOperations = append(observedOperations, op)
			if op == "UpdateMany" {
				return context.Canceled
			}

			return nil
		},
	}

	wrapped := recorder.WrapCRUD(recorder.WrapCRUD(probe, resource), resource)
	if got, err := wrapped.Get(ctx, filter, opts); !errors.Is(err, sentinel) || !reflect.DeepEqual(got, entity) {
		t.Fatalf("Get: %v %v", got, err)
	}

	for _, call := range []struct {
		name string
		fn   func(context.Context, ports.Filter[C], E, ports.Opts[O]) (E, error)
		want error
	}{
		{"Create", wrapped.Create, nil}, {"Update", wrapped.Update, nil}, {"Put", wrapped.Put, nil},
	} {
		got, err := call.fn(ctx, filter, entity, opts)
		if !errors.Is(err, call.want) || !reflect.DeepEqual(got, entity) {
			t.Fatalf("%s: %v %v", call.name, got, err)
		}
	}

	if err := wrapped.Delete(ctx, filter, entity, opts); err != nil {
		t.Fatal(err)
	}

	if all, err := wrapped.All(ctx, filter, opts); err != nil || len(all) != 1 || !reflect.DeepEqual(all[0], entity) {
		t.Fatalf("All: %v %v", all, err)
	}

	if batch, err := wrapped.UpdateMany(ctx, items); !errors.Is(err, context.Canceled) || len(batch) != 2 {
		t.Fatalf("UpdateMany: %v %v", batch, err)
	}

	if batch, err := wrapped.PutMany(ctx, items); err != nil || len(batch) != 2 {
		t.Fatalf("PutMany: %v %v", batch, err)
	}

	spans := mem.Ended()
	if len(observedOperations) != 8 || len(spans) != 16 {
		t.Fatalf("вызовы %v, сегменты %d", observedOperations, len(spans))
	}

	for index := 0; index < len(spans); index += 2 {
		inner, outer := spans[index], spans[index+1]
		if inner.Parent().SpanID() != outer.SpanContext().SpanID() || outer.Parent().SpanID() != parent.SpanContext().SpanID() {
			t.Fatalf("связь сегментов %s", inner.Name())
		}

		want := sourceLabel
		if index >= 12 {
			want = "mixed"
		}

		var got string

		for _, attr := range inner.Attributes() {
			if attr.Key == "crud.source" {
				got = attr.Value.AsString()
			}
		}

		if got != want {
			t.Fatalf("атрибут операции %s: %s", inner.Name(), got)
		}
	}
}

func TestCRUDDecorator(t *testing.T) {
	t.Run("тег", func(t *testing.T) {
		runCRUDDecorator(t, CRUDTag, "значение", ports.TagCriteria{ID: 5}, ports.TagOpts{TogglePaused: true}, ports.CRUDSourceCatalog, "catalog")
	})
	t.Run("черновик", func(t *testing.T) {
		runCRUDDecorator(t, CRUDDraft, ports.Draft{Step: ports.TagStep}, ports.DraftCriteria{LearnerID: 151}, ports.DraftOpts{}, ports.CRUDSourceCatalog, "catalog")
	})
	t.Run("карточка MCP", func(t *testing.T) {
		runCRUDDecorator(t, CRUDQuestion, "карточка", ports.QuestionCriteria{ID: 5}, ports.QuestionOpts{}, ports.CRUDSourceMCP, "mcp")
	})
}

func exportCRUDProbe(ctx context.Context, recorder *Recorder) error {
	tags := recorder.WrapCRUD(crudProbe[int, ports.TagCriteria, ports.TagOpts]{
		one: func(context.Context, string, ports.Filter[ports.TagCriteria], int, ports.Opts[ports.TagOpts]) error {
			return nil
		},
	}, CRUDTag)
	if _, err := tags.Get(ctx, ports.Filter[ports.TagCriteria]{}, ports.Opts[ports.TagOpts]{}); err != nil {
		return err
	}

	drafts := recorder.WrapCRUD(crudProbe[ports.Draft, ports.DraftCriteria, ports.DraftOpts]{
		one: func(context.Context, string, ports.Filter[ports.DraftCriteria], ports.Draft, ports.Opts[ports.DraftOpts]) error {
			return nil
		},
	}, CRUDDraft)
	_, err := drafts.Get(ctx, ports.Filter[ports.DraftCriteria]{}, ports.Opts[ports.DraftOpts]{})

	return err
}
