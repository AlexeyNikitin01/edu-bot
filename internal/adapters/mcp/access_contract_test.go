package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/question"
	"bot/internal/ports"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"
)

func TestMCPAccessContract(t *testing.T) {
	ctx := t.Context()
	digest := sha256.Sum256([]byte("test token"))

	creds := []config.MCPCredential{{LearnerID: 42, TokenDigest: digest}}
	if _, err := BindAccount(creds, sha256.Sum256([]byte("unknown"))); !errors.Is(err, catalog.ErrMCPUnauthorized) {
		t.Fatalf("unknown token returned %v", err)
	}

	id, err := BindAccount(creds, digest)
	if err != nil {
		t.Fatal(err)
	}

	finder := &mcpTestFinder{}

	auth, err := OpenSession(ctx, id, catalog.NewMCPAccess(finder))
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(auth)
	server.limiter = rate.NewLimiter(0, 20)

	card := question.State{ID: 13, Kind: question.Card, TagID: 9, Text: "Q"}
	if err := RegisterQuestionTools(server, batchToolsStub{cardToolsStub{card: card}}); err != nil {
		t.Fatal(err)
	}

	card.Kind = question.Task
	if err := RegisterTaskTools(server, batchToolsStub{cardToolsStub{card: card}}); err != nil {
		t.Fatal(err)
	}

	client := connectCardTestClient(t, server)

	finder.blocked.Store(true)

	const put = `"text":"Q","tagId":"9","answers":[{"text":"A","correct":true}]`
	for _, tt := range []struct {
		name, args string
	}{
		{"create", `{` + put + `}`},
		{"get", `{"id":"13"}`},
		{"all", `{}`},
		{"update", `{"id":"13","patch":{"text":"Q"}}`},
		{"put", `{"id":"13",` + put + `}`},
		{"delete", `{"id":"13"}`},
		{"update_many", `{"items":[]}`},
		{"put_many", `{"items":[]}`},
	} {
		for _, group := range []string{"questions", "tasks"} {
			t.Run(group+"_"+tt.name, func(t *testing.T) {
				assertMCPFailure(t, client, group+"_"+tt.name, tt.args, "unauthorized", nil)
			})
		}
	}

	finder.blocked.Store(false)
	assertMCPFailure(t, client, "questions_all", `{"learnerId":"43"}`, "invalid_argument", nil)
	assertMCPFailure(t, client, "tasks_update_many", `{"items":[{"id":"13","patch":{"text":"Q"}},{"id":"14","patch":{"text":"Q"},"learnerId":"43"}]}`, "invalid_argument", new(1))
	assertMCPFailure(t, client, "questions_get", `{"id":13}`, "invalid_argument", nil)
	assertMCPFailure(t, client, "tasks_put", `{"id":"13","text":"Q","tagId":"9","answers":null}`, "invalid_argument", nil)
	assertMCPFailure(t, client, "questions_all", `{}`, "rate_limited", nil)
}

func TestMCPCancelledToolResult(t *testing.T) {
	auth, err := OpenSession(t.Context(), 42, catalog.NewMCPAccess(&mcpTestFinder{}))
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(auth)
	for _, tt := range []struct {
		name  string
		cause error
	}{{"cancelled", context.Canceled}, {"deadline", context.DeadlineExceeded}} {
		err := RegisterCardTool(server, GetCard, tt.name, "Тест отмены", func(context.Context, ports.CRUDScope, Selector) (any, error) {
			return nil, tt.cause
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	client := connectCardTestClient(t, server)
	for _, name := range []string{"cancelled", "deadline"} {
		t.Run(name, func(t *testing.T) {
			assertMCPFailure(t, client, name, `{"id":"13"}`, "cancelled", nil)
		})
	}
}

func assertMCPFailure(t *testing.T, client *protocol.ClientSession, tool, args, code string, index *int) {
	t.Helper()

	reply, err := client.CallTool(t.Context(), &protocol.CallToolParams{Name: tool, Arguments: json.RawMessage(args)})
	if err != nil || !reply.IsError {
		t.Fatalf("%s returned %+v, %v", tool, reply, err)
	}

	var payload errorPayload

	raw, err := json.Marshal(reply.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}

	if payload.Error.Code != code || !reflect.DeepEqual(payload.Error.ItemIndex, index) {
		t.Fatalf("%s returned %s, expected %s at %v", tool, raw, code, index)
	}

	if len(reply.Content) != 1 {
		t.Fatalf("%s returned %d content blocks", tool, len(reply.Content))
	}

	block, ok := reply.Content[0].(*protocol.TextContent)

	var text errorPayload
	if !ok || json.Unmarshal([]byte(block.Text), &text) != nil || !reflect.DeepEqual(text, payload) {
		t.Fatalf("%s returned a different text error", tool)
	}
}
