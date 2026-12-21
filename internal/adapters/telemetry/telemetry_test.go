package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"bot/internal/ports"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestOTLPExport(t *testing.T) {
	bodies := make(chan string, 1)

	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/traces" || r.Header.Get("Content-Type") != "application/x-protobuf" {
			t.Errorf("неверный запрос экспорта: %s %s", r.Method, r.URL.Path)
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}

		bodies <- string(body)

		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer collector.Close()

	signals, err := Start(t.Context(), "", collector.URL+"/v1/traces", func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}

	_ = signals.Observe(t.Context(), Identify, func(ctx context.Context) error {
		return signals.Observe(ctx, PostgresLearner, func(context.Context) error { return errors.New("secret-token-123") })
	})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err = signals.Close(ctx); err != nil {
		t.Fatal(err)
	}

	select {
	case body := <-bodies:
		for _, expected := range []string{"tg-bot", "learner.identify", "postgres.learner"} {
			if !strings.Contains(body, expected) {
				t.Errorf("нет поля %q в трассе", expected)
			}
		}

		if strings.Contains(body, "secret-token-123") {
			t.Fatal("секрет попал в трассу")
		}
	case <-ctx.Done():
		t.Fatal("экспорт не выполнен")
	}
}

type audioTelemetryProbe struct{}

func (audioTelemetryProbe) Synthesize(context.Context, string) ([]byte, error) {
	return nil, errors.Join(ports.ErrAudioLanguage, errors.New("private flashcard"))
}

func TestAudioSignals(t *testing.T) {
	mem := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(mem))

	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	tracer := provider.Tracer("test")
	recorder := NewRecorder(tracer)

	ctx, parent := tracer.Start(t.Context(), "study")
	defer parent.End()

	if _, err := recorder.WrapSpeech(audioTelemetryProbe{}).Synthesize(ctx, "private flashcard"); !errors.Is(err, ports.ErrAudioLanguage) {
		t.Fatalf("результат синтеза: %v", err)
	}

	spans := mem.Ended()
	if len(spans) != 1 || spans[0].Name() != "study.audio.synthesize" ||
		spans[0].Parent().SpanID() != parent.SpanContext().SpanID() || len(spans[0].Events()) != 0 {
		t.Fatalf("трассировка синтеза: %v", spans)
	}

	values := map[string]string{}
	for _, field := range spans[0].Attributes() {
		values[string(field.Key)] = field.Value.AsString()
	}

	if len(values) != 2 || values["outcome"] != "error" || values["audio.failure"] != "language" {
		t.Fatalf("атрибуты синтеза: %v", values)
	}

	response := httptest.NewRecorder()
	recorder.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	body := response.Body.String()
	if !strings.Contains(body, `tg_bot_operations_total{operation="study.audio.synthesize",outcome="error"} 1`) ||
		!strings.Contains(body, `tg_bot_operation_duration_seconds_count{operation="study.audio.synthesize",outcome="error"} 1`) ||
		strings.Contains(body, "private flashcard") {
		t.Fatalf("метрики синтеза: %s", body)
	}
}

func TestJaegerDelivery(t *testing.T) {
	endpoint, ui := os.Getenv("TG_BOT_TEST_JAEGER_OTLP"), os.Getenv("TG_BOT_TEST_JAEGER_QUERY")
	if endpoint == "" || ui == "" {
		t.Skip("укажите тестовые адреса Jaeger")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	signals, err := Start(ctx, "", endpoint, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}

	var traceID string

	if err = signals.Observe(ctx, Identify, func(ctx context.Context) error {
		traceID = trace.SpanContextFromContext(ctx).TraceID().String()
		if err := signals.Observe(ctx, PostgresLearner, func(context.Context) error { return nil }); err != nil {
			return err
		}

		if _, err := signals.WrapSpeech(audioTelemetryProbe{}).Synthesize(ctx, "private flashcard"); !errors.Is(err, ports.ErrAudioLanguage) {
			return errors.New("неожиданный результат синтеза")
		}

		return exportCRUDProbe(ctx, signals.Recorder)
	}); err != nil {
		t.Fatal(err)
	}

	if err = signals.Close(ctx); err != nil {
		t.Fatal(err)
	}

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(ui, "/")+"/api/traces/"+traceID, nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err == nil {
			var body struct {
				Data []struct {
					Spans []struct {
						Operation string `json:"operationName"`
					} `json:"spans"`
				} `json:"data"`
			}

			decodeErr := json.NewDecoder(response.Body).Decode(&body)

			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK && decodeErr == nil {
				names := map[string]bool{}

				for _, item := range body.Data {
					for _, span := range item.Spans {
						names[span.Operation] = true
					}
				}

				if names["learner.identify"] && names["postgres.learner"] && names["postgres.tag.get"] && names["redis.draft.get"] &&
					names["study.audio.synthesize"] {
					return
				}
			}
		}

		select {
		case <-ctx.Done():
			t.Fatalf("Jaeger не вернул все ожидаемые сегменты трассы %s", traceID)
		case <-ticker.C:
		}
	}
}

func TestObserveSignals(t *testing.T) {
	for _, tt := range []struct {
		name    string
		err     error
		outcome string
	}{
		{"успех", nil, "success"},
		{"ошибка с чувствительными данными", errors.New("secret-token-123"), "error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mem := tracetest.NewSpanRecorder()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(mem))

			t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

			r := NewRecorder(tp.Tracer("test"))
			ctx, parent := tp.Tracer("test").Start(context.Background(), "parent")
			err := r.Observe(ctx, Identify, func(ctx context.Context) error {
				if got := trace.SpanContextFromContext(ctx); !got.IsValid() || got.TraceID() != parent.SpanContext().TraceID() || got.SpanID() == parent.SpanContext().SpanID() {
					t.Fatal("контекст не передан дочернему вызову")
				}

				return tt.err
			})

			parent.End()

			if err != tt.err {
				t.Fatalf("ошибка изменилась: %v", err)
			}

			span := mem.Ended()[0]
			if span.Name() != "learner.identify" || span.Parent().SpanID() != parent.SpanContext().SpanID() || len(span.Events()) != 0 ||
				len(span.Attributes()) != 1 || span.Attributes()[0].Value.AsString() != tt.outcome {
				t.Fatalf("неверные поля сегмента: %v", span.Attributes())
			}

			metrics := httptest.NewRecorder()
			r.Handler().ServeHTTP(metrics, httptest.NewRequest("GET", "/metrics", nil))

			body := metrics.Body.String()
			for _, wanted := range []string{"tg_bot_operations_total", "tg_bot_operation_duration_seconds_count", "outcome=\"" + tt.outcome + "\""} {
				if !strings.Contains(body, wanted) {
					t.Errorf("нет метрики %q", wanted)
				}
			}

			if strings.Contains(body, "secret-token-123") {
				t.Fatal("секрет попал в метрики")
			}
		})
	}
}
