package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/ports"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"
)

func TestMCPArguments(t *testing.T) {
	for _, tt := range []struct {
		name   string
		op     CardOperation
		raw    string
		target func() any
		index  int
		want   error
	}{
		{"default list", ListCards, "", func() any { return &ListInput{} }, -1, nil},
		{"integer limit with exponent", ListCards, `{"limit":1e2}`, func() any { return &ListInput{} }, -1, nil},
		{"limit out of range", ListCards, `{"limit":101}`, func() any { return &ListInput{} }, -1, ports.ErrCRUDInvalid},
		{"largest id", GetCard, `{"id":"9223372036854775807"}`, func() any { return &Selector{} }, -1, nil},
		{"id overflow", GetCard, `{"id":"9223372036854775808"}`, func() any { return &Selector{} }, -1, ports.ErrCRUDInvalid},
		{"id with leading zero", GetCard, `{"id":"01"}`, func() any { return &Selector{} }, -1, ports.ErrCRUDInvalid},
		{"id as number", GetCard, `{"id":42}`, func() any { return &Selector{} }, -1, ports.ErrCRUDInvalid},
		{"both selectors", GetCard, `{"id":"42","key":"95ff18b4-881f-45a9-9f33-e552210f480b"}`, func() any { return &Selector{} }, -1, ports.ErrCRUDInvalid},
		{"UUIDv4", GetCard, `{"key":"95ff18b4-881f-45a9-9f33-e552210f480b"}`, func() any { return &Selector{} }, -1, nil},
		{"UUIDv7", GetCard, `{"key":"95ff18b4-881f-75a9-9f33-e552210f480b"}`, func() any { return &Selector{} }, -1, ports.ErrCRUDInvalid},
		{"explicit null", UpdateCard, `{"id":"42","patch":{"text":null}}`, func() any { return &UpdateInput{} }, -1, ports.ErrCRUDInvalid},
		{"empty patch", UpdateCard, `{"id":"42","patch":{}}`, func() any { return &UpdateInput{} }, -1, ports.ErrCRUDInvalid},
		{"no correct answer", CreateCard, `{"text":"Q","tagId":"4","answers":[{"text":"A","correct":false}]}`, func() any { return &CreateInput{} }, -1, ports.ErrCRUDInvalid},
		{"id on new answer", CreateCard, `{"text":"Q","tagId":"4","answers":[{"id":"1","text":"A","correct":true}]}`, func() any { return &CreateInput{} }, -1, ports.ErrCRUDInvalid},
		{"valid put", PutCard, `{"key":"95ff18b4-881f-45a9-9f33-e552210f480b","text":"Q","tagId":"4","answers":[{"text":"A","correct":true}]}`, func() any { return &PutInput{} }, -1, nil},
		{"empty batch", PutCards, `{"items":[]}`, func() any { return &BatchInput[PutInput]{} }, -1, nil},
		{"batch schema error", UpdateCards, `{"items":[{"id":"42","patch":{"text":"Q"}},{"id":"43","patch":{"text":null}}]}`, func() any { return &BatchInput[UpdateInput]{} }, 1, ports.ErrCRUDInvalid},
		{"batch semantic error", UpdateCards, `{"items":[{"id":"42","patch":{"text":"Q"}},{"id":"43","patch":{"text":" "}}]}`, func() any { return &BatchInput[UpdateInput]{} }, 1, ports.ErrCRUDInvalid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input, output := tt.op.schemas()
			if _, err := output.Resolve(nil); err != nil {
				t.Fatal(err)
			}

			validator, err := resolveArguments(input)
			if err != nil {
				t.Fatal(err)
			}

			err = validator.decode(json.RawMessage(tt.raw), tt.target())
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			var item *ports.CRUDItemError
			if errors.As(err, &item) != (tt.index >= 0) || item != nil && item.Index != tt.index {
				t.Fatalf("item = %v, want index %d", item, tt.index)
			}
		})
	}
}

type mcpTestFinder struct {
	blocked atomic.Bool
}

func (f *mcpTestFinder) Find(_ context.Context, id learner.ID) (learner.Learner, bool, error) {
	person, err := learner.Restore(id, f.blocked.Load())
	return person, true, err
}

func TestMCPGuardedTool(t *testing.T) {
	ctx := t.Context()
	finder := &mcpTestFinder{}
	token := sha256.Sum256([]byte("test token"))
	credentials := []config.MCPCredential{{LearnerID: 42, TokenDigest: token}}

	if _, err := BindAccount(credentials, sha256.Sum256([]byte("wrong token"))); !errors.Is(err, catalog.ErrMCPUnauthorized) {
		t.Fatalf("unexpected error: %v", err)
	}

	id, err := BindAccount(credentials, token)
	if err != nil {
		t.Fatal(err)
	}

	auth, err := OpenSession(ctx, id, catalog.NewMCPAccess(finder))
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(auth)
	server.limiter = rate.NewLimiter(0, 3)

	var calls atomic.Int32

	err = RegisterCardTool(server, GetCard, "example_get", "Тестовое чтение", func(ctx context.Context, scope ports.CRUDScope, selector Selector) (any, error) {
		calls.Add(1)

		deadline, ok := ctx.Deadline()
		if scope.LearnerID != 42 || selector.Criteria(question.Card).ID != 7 || !ok || time.Until(deadline) > callTimeout {
			return nil, errors.New("неправильная область или срок")
		}

		state := question.State{ID: 7, TagID: 9, Kind: question.Card, Text: "Q"}

		return map[string]any{"card": CardFromState(state)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	serverTransport, clientTransport := protocol.NewInMemoryTransports()

	serverSession, err := server.sdk.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = serverSession.Close() })

	client := protocol.NewClient(&protocol.Implementation{Name: "test", Version: "1"}, nil)

	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = clientSession.Close() })

	for _, tt := range []struct {
		name, want string
		args       map[string]any
		blocked    bool
	}{
		{"valid scope", "", map[string]any{"id": "7"}, false},
		{"spoofed scope", "invalid_argument", map[string]any{"id": "7", "learnerId": "43"}, false},
		{"blocked after connection", "unauthorized", map[string]any{"id": "7"}, true},
		{"rate limit", "rate_limited", map[string]any{"id": "7"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			finder.blocked.Store(tt.blocked)

			result, err := clientSession.CallTool(ctx, &protocol.CallToolParams{Name: "example_get", Arguments: tt.args})
			if err != nil {
				t.Fatal(err)
			}

			if tt.want == "" {
				if result.IsError {
					t.Fatalf("unexpected tool error: %v", result.StructuredContent)
				}

				return
			}

			text, ok := result.Content[0].(*protocol.TextContent)
			if !result.IsError || !ok || !strings.Contains(text.Text, `"code":"`+tt.want+`"`) {
				t.Fatalf("unexpected result: %v", result.StructuredContent)
			}
		})
	}

	if calls.Load() != 1 {
		t.Fatalf("handler called %d times, want 1", calls.Load())
	}
}

func TestMCPToolFailure(t *testing.T) {
	raw := errors.New("internal-secret")
	for _, tt := range []struct {
		name, want string
		cause      error
		write      bool
		batch      bool
		index      *int
	}{
		{"unknown commit takes precedence", "outcome_unknown", &ports.CRUDItemError{Index: 0, Err: errors.Join(ports.ErrSaveUnknown, context.Canceled, raw)}, true, true, nil},
		{"read failure", "unavailable", errors.Join(ports.ErrSaveUnknown, raw), false, false, nil},
		{"batch error", "not_found", &ports.CRUDItemError{Index: 0, Err: errors.Join(ports.ErrCRUDNotFound, raw)}, true, true, new(0)},
		{"single error", "not_found", &ports.CRUDItemError{Index: 0, Err: ports.ErrCRUDNotFound}, true, false, nil},
		{"invalid index", "not_found", &ports.CRUDItemError{Index: maxBatchSize, Err: ports.ErrCRUDNotFound}, true, true, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := toolFailure(tt.cause, tt.write, tt.batch)
			if err != nil {
				t.Fatal(err)
			}

			encoded := result.StructuredContent.(json.RawMessage)

			var body errorPayload

			if err := json.Unmarshal(encoded, &body); err != nil {
				t.Fatal(err)
			}

			if !result.IsError || body.Error.Code != tt.want || strings.Contains(string(encoded), raw.Error()) {
				t.Fatalf("unexpected tool failure: %s", encoded)
			}

			if (body.Error.ItemIndex == nil) != (tt.index == nil) || tt.index != nil && *body.Error.ItemIndex != *tt.index {
				t.Fatalf("unexpected batch index: %s", encoded)
			}
		})
	}
}
