package mcp

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"bot/internal/adapters/telemetry"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestMCPTelemetry(t *testing.T) {
	mem := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(mem))

	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	recorder := telemetry.NewRecorder(provider.Tracer("test"))

	auth, err := OpenSession(t.Context(), 42, catalog.NewMCPAccess(&mcpTestFinder{}))
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(auth).WithTelemetry(recorder)

	const private = "private-user-input"

	card := question.State{ID: 13, Kind: question.Card, TagID: 9, Text: private}

	service := batchToolsStub{cardToolsStub{card: card}}
	if err := RegisterQuestionTools(server, service); err != nil {
		t.Fatal(err)
	}

	err = RegisterCardTool(server, GetCard, "tasks_get", "Тест ошибки", func(ctx context.Context, _ ports.CRUDScope, _ Selector) (any, error) {
		return nil, recorder.Observe(ctx, telemetry.PostgresLearner, func(context.Context) error { return errors.New(private) })
	})
	if err != nil {
		t.Fatal(err)
	}

	client := connectCardTestClient(t, server)

	result, err := client.CallTool(t.Context(), &protocol.CallToolParams{Name: "questions_get", Arguments: map[string]string{"key": sampleKey}})
	if err != nil || result.IsError {
		t.Fatalf("get returned %+v, %v", result, err)
	}

	assertMCPFailure(t, client, "questions_get", `{"id":"13","learnerId":"`+private+`"}`, "invalid_argument", nil)
	assertMCPFailure(t, client, "tasks_get", `{"id":"13"}`, "unavailable", nil)

	spans := mem.Ended()
	if len(spans) != 4 {
		t.Fatalf("recorded %d spans, want 4", len(spans))
	}

	for i, want := range []struct {
		name   string
		status codes.Code
	}{{"mcp.question.get", codes.Unset}, {"mcp.question.get", codes.Error}, {"postgres.learner", codes.Error}, {"mcp.task.get", codes.Error}} {
		span := spans[i]
		if span.Name() != want.name || span.Status().Code != want.status || span.EndTime().IsZero() || span.EndTime().Before(span.StartTime()) ||
			len(span.Attributes()) != 1 || span.Attributes()[0].Key != "outcome" ||
			span.Status().Description != "" || len(span.Events()) != 0 {
			t.Fatalf("unexpected span %s: %v %v", span.Name(), span.Status(), span.Attributes())
		}
	}

	if spans[2].Parent().SpanID() != spans[3].SpanContext().SpanID() {
		t.Fatal("repository span has no MCP parent")
	}

	response := httptest.NewRecorder()
	recorder.Handler().ServeHTTP(response, httptest.NewRequest("GET", "/metrics", nil))

	metrics := response.Body.String()
	for _, line := range []string{
		`tg_bot_operations_total{operation="mcp.question.get",outcome="success"} 1`,
		`tg_bot_operations_total{operation="mcp.question.get",outcome="error"} 1`,
		`tg_bot_operation_duration_seconds_count{operation="mcp.question.get",outcome="success"} 1`,
		`tg_bot_operation_duration_seconds_count{operation="mcp.task.get",outcome="error"} 1`,
	} {
		if !strings.Contains(metrics, line) {
			t.Errorf("missing metric %s", line)
		}
	}

	if strings.Contains(metrics, private) || strings.Contains(metrics, sampleKey) {
		t.Fatal("metrics contain private values")
	}
}
