package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
)

type cardToolsStub struct {
	cardService
	card question.State
}

func (s cardToolsStub) Create(_ context.Context, scope ports.CRUDScope, q question.State) (question.State, error) {
	if scope.LearnerID != 42 || q.Kind != s.card.Kind || q.TagID != 9 || len(q.Answers) != 1 {
		return question.State{}, ports.ErrCRUDInvalid
	}

	return s.card, nil
}

func (s cardToolsStub) Get(_ context.Context, _ ports.CRUDScope, criteria ports.QuestionCriteria) (question.State, error) {
	if criteria.ID != s.card.ID || criteria.Kind != s.card.Kind {
		return question.State{}, ports.ErrCRUDNotFound
	}

	return s.card, nil
}

func (s cardToolsStub) List(_ context.Context, _ ports.CRUDScope, criteria ports.QuestionCriteria, limit int) ([]question.State, int64, error) {
	if criteria.TagID != 9 || criteria.AfterID != 3 || criteria.Kind != s.card.Kind || limit != 1 {
		return nil, 0, ports.ErrCRUDInvalid
	}

	return []question.State{s.card}, s.card.ID, nil
}

func (s cardToolsStub) Update(_ context.Context, _ ports.CRUDScope, patch question.State, fields ports.QuestionFields) (question.State, error) {
	if fields != ports.QuestionText || patch.ID != s.card.ID || patch.Kind != s.card.Kind {
		return question.State{}, ports.ErrCRUDInvalid
	}

	card := s.card
	card.Text = patch.Text

	return card, nil
}

func (s cardToolsStub) Delete(_ context.Context, _ ports.CRUDScope, id int64) error {
	if id != s.card.ID {
		return ports.ErrCRUDNotFound
	}

	return nil
}

func TestMCPQuestionTools(t *testing.T) {
	ctx := t.Context()

	auth, err := OpenSession(ctx, 42, catalog.NewMCPAccess(&mcpTestFinder{}))
	if err != nil {
		t.Fatal(err)
	}

	s := NewServer(auth)
	card := question.State{ID: 11, Kind: question.Card, TagID: 9, Text: "Q", Answers: []question.Answer{{ID: 4, Correct: true, Text: "A"}}}

	if err := RegisterQuestionTools(s, cardToolsStub{card: card}); err != nil {
		t.Fatal(err)
	}

	session := connectCardTestClient(t, s)

	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 8 {
		t.Fatalf("unexpected tools: %v, %v", list, err)
	}

	for _, tool := range list.Tools {
		if tool.InputSchema == nil || tool.OutputSchema == nil || tool.Description == "" {
			t.Fatalf("missing metadata for %s", tool.Name)
		}
	}

	for _, tt := range []struct {
		name, args, expected string
		failed               bool
	}{
		{"create", `{"text":"Q","tagId":"9","answers":[{"text":"A","correct":true}]}`, `{"card":{"id":"11","kind":"question","text":"Q","tagId":"9","answers":[{"id":"4","text":"A","correct":true}]}}`, false},
		{"get", `{"id":"11"}`, `{"card":{"id":"11","kind":"question","text":"Q","tagId":"9","answers":[{"id":"4","text":"A","correct":true}]}}`, false},
		{"all", `{"tagId":"9","afterId":"3","limit":1}`, `{"items":[{"id":"11","kind":"question","text":"Q","tagId":"9","answers":[{"id":"4","text":"A","correct":true}]}],"nextAfterId":"11"}`, false},
		{"update", `{"id":"11","patch":{"text":"Q2"}}`, `{"card":{"id":"11","kind":"question","text":"Q2","tagId":"9","answers":[{"id":"4","text":"A","correct":true}]}}`, false},
		{"delete", `{"id":"11"}`, `{"id":"11","deleted":true}`, false},
		{"get", `{"id":"12"}`, "not_found", true},
		{"update", `{"id":"11","patch":{"text":"Q2","answers":null}}`, "invalid_argument", true},
	} {
		t.Run(tt.name+" "+tt.args, func(t *testing.T) {
			result, err := session.CallTool(ctx, &protocol.CallToolParams{Name: "questions_" + tt.name, Arguments: json.RawMessage(tt.args)})
			if err != nil || result.IsError != tt.failed {
				t.Fatalf("result = %+v, error = %v", result, err)
			}

			content := result.Content[0].(*protocol.TextContent).Text

			if tt.failed {
				var failure errorPayload
				if err := json.Unmarshal([]byte(content), &failure); err != nil || failure.Error.Code != tt.expected {
					t.Fatalf("unexpected failure: %s (%v)", content, err)
				}

				return
			}

			if content != tt.expected {
				t.Fatalf("result = %s, want %s", content, tt.expected)
			}
		})
	}
}

func connectCardTestClient(t *testing.T, s *Server) *protocol.ClientSession {
	t.Helper()

	ctx := t.Context()
	st, ct := protocol.NewInMemoryTransports()

	serverSession, err := s.sdk.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = serverSession.Close() })

	client := protocol.NewClient(&protocol.Implementation{Name: "test", Version: "1"}, nil)

	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = session.Close() })

	return session
}
