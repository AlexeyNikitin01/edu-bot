package telemetry

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type Operation uint8

const (
	Identify Operation = iota + 1
	PostgresLearner
)

func nameOf(operation Operation) string {
	switch operation {
	case Identify:
		return "learner.identify"
	case PostgresLearner:
		return "postgres.learner"
	case CreateQuestion:
		return "catalog.create"
	case ImportQuestions:
		return "catalog.import"
	case PostgresQuestion:
		return "postgres.question"
	case RedisDraft:
		return "redis.draft"
	case ReviewQuestion:
		return "study.review"
	case DispatchQuestions:
		return "study.dispatch"
	case SendQuestion:
		return "telegram.delivery"
	case ReviewPostgres:
		return "postgres.review"
	case ReviewRedis:
		return "redis.waiting"
	case ManageCatalog:
		return "catalog.manage"
	case PostgresCatalog:
		return "postgres.catalog"
	case PracticeTask:
		return "study.practice"
	case PracticePostgres:
		return "postgres.practice"
	case ReadTagAudio:
		return "study.audio.setting.read"
	case WriteTagAudio:
		return "study.audio.setting.write"
	case SynthesizeCardAudio:
		return "study.audio.synthesize"
	case SendCardAudio:
		return "study.audio.send"
	default:
		return "unknown"
	}
}

type Recorder struct {
	tracer     trace.Tracer
	handler    http.Handler
	operations *prometheus.CounterVec
	duration   *prometheus.HistogramVec
}

func NewRecorder(tracer trace.Tracer) *Recorder {
	registry := prometheus.NewRegistry()
	labels := []string{"operation", "outcome"}
	operations := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tg_bot_operations_total",
		Help: "Завершённые операции бота по типу и результату.",
	}, labels)
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "tg_bot_operation_duration_seconds",
		Help: "Длительность операций бота в секундах.",
	}, labels)
	registry.MustRegister(operations, duration)

	return &Recorder{tracer: tracer, handler: promhttp.HandlerFor(registry, promhttp.HandlerOpts{}), operations: operations, duration: duration}
}

func (r *Recorder) Handler() http.Handler { return r.handler }

func (r *Recorder) For(operation Operation) func(context.Context, func(context.Context) error) error {
	return func(ctx context.Context, call func(context.Context) error) error {
		return r.Observe(ctx, operation, call)
	}
}

func (r *Recorder) Observe(ctx context.Context, operation Operation, call func(context.Context) error) error {
	return r.observe(ctx, nameOf(operation), call)
}

func (r *Recorder) ForMCP(tool string) func(context.Context, func(context.Context) error) error {
	group, action, _ := strings.Cut(tool, "_")
	name := "mcp.unknown"

	switch action {
	case "create", "get", "all", "update", "put", "delete", "update_many", "put_many":
		switch group {
		case "questions":
			name = "mcp.question." + action
		case "tasks":
			name = "mcp.task." + action
		case "tags":
			if action == "create" {
				name = "mcp.tag.create"
			}
		}
	}

	return func(ctx context.Context, call func(context.Context) error) error {
		return r.observe(ctx, name, call)
	}
}

func (r *Recorder) observe(ctx context.Context, name string, call func(context.Context) error) error {
	ctx, span := r.tracer.Start(ctx, name)
	defer span.End()

	start := time.Now()
	err := call(ctx)

	outcome := "success"
	if err != nil {
		outcome = "error"

		span.SetStatus(codes.Error, "")
	}

	span.SetAttributes(attribute.String("outcome", outcome))
	r.operations.WithLabelValues(name, outcome).Inc()
	r.duration.WithLabelValues(name, outcome).Observe(time.Since(start).Seconds())

	return err
}

type Runtime struct {
	*Recorder
	provider *sdktrace.TracerProvider
	server   *http.Server
}

func Start(ctx context.Context, metricsAddr, tracesURL string, onServerError func(error)) (*Runtime, error) {
	options := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "tg-bot"))),
		sdktrace.WithSampler(sdktrace.NeverSample()),
	}

	if tracesURL != "" {
		exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(tracesURL))
		if err != nil {
			return nil, err
		}

		options = append(options, sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())), sdktrace.WithBatcher(exporter))
	}

	provider := sdktrace.NewTracerProvider(options...)

	result := &Runtime{Recorder: NewRecorder(provider.Tracer("bot")), provider: provider}
	if metricsAddr == "" {
		return result, nil
	}

	listener, err := net.Listen("tcp", metricsAddr)
	if err != nil {
		_ = provider.Shutdown(ctx)
		return nil, err
	}

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", result.Handler())

	result.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := result.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) && onServerError != nil {
			onServerError(err)
		}
	}()

	return result, nil
}

func (r *Runtime) Close(ctx context.Context) error {
	var err error
	if r.server != nil {
		err = r.server.Shutdown(ctx)
	}

	return errors.Join(err, r.provider.Shutdown(ctx))
}
