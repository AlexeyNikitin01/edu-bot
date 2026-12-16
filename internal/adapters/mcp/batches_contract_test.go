package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
)

const sampleKey = "95ff18b4-881f-45a9-9f33-e552210f480b"

type batchToolsStub struct{ cardToolsStub }

func (s batchToolsStub) Get(_ context.Context, _ ports.CRUDScope, criteria ports.QuestionCriteria) (question.State, error) {
	if criteria.ClientKey != sampleKey || criteria.Kind != s.card.Kind {
		return question.State{}, ports.ErrCRUDNotFound
	}

	return s.card, nil
}

func (s batchToolsStub) Put(_ context.Context, scope ports.CRUDScope, input catalog.CardPut) (question.State, error) {
	if scope.LearnerID != 42 || input.Target.ClientKey != sampleKey || input.State.Kind != s.card.Kind || len(input.State.Answers) != 1 {
		return question.State{}, ports.ErrCRUDInvalid
	}

	return s.card, nil
}

func (s batchToolsStub) PutMany(_ context.Context, _ ports.CRUDScope, items []catalog.CardPut) ([]question.State, error) {
	if len(items) == 0 {
		return nil, nil
	}

	if len(items) != 2 || items[0].Target.ID != 14 || items[1].Target.ClientKey != sampleKey {
		return nil, ports.ErrCRUDInvalid
	}

	second := s.card
	second.ID = 14

	return []question.State{second, s.card}, nil
}

func (s batchToolsStub) UpdateMany(_ context.Context, _ ports.CRUDScope, items []catalog.CardPatch) ([]question.State, error) {
	if len(items) == 0 {
		return nil, nil
	}

	if len(items) != 2 || items[0].State.ID != 15 || items[0].Fields != ports.QuestionText {
		return nil, ports.ErrCRUDInvalid
	}

	if items[1].State.ID != s.card.ID {
		return nil, &ports.CRUDItemError{Index: 1, Err: ports.ErrCRUDNotFound}
	}

	first := s.card
	first.ID = items[0].State.ID

	return []question.State{first, s.card}, nil
}

func TestMCPBatchTools(t *testing.T) {
	ctx := t.Context()

	auth, err := OpenSession(ctx, 42, catalog.NewMCPAccess(&mcpTestFinder{}))
	if err != nil {
		t.Fatal(err)
	}

	s := NewServer(auth)
	card := question.State{ID: 13, Kind: question.Card, TagID: 9, Text: "Q"}

	if err := RegisterQuestionTools(s, batchToolsStub{cardToolsStub{card: card}}); err != nil {
		t.Fatal(err)
	}

	card.Kind = question.Task

	if err := RegisterTaskTools(s, batchToolsStub{cardToolsStub{card: card}}); err != nil {
		t.Fatal(err)
	}

	client := connectCardTestClient(t, s)

	list, err := client.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 16 {
		t.Fatalf("unexpected tools: %v, %v", list, err)
	}

	const body = `"text":"Q","tagId":"9","answers":[{"text":"A","correct":true}]`

	const newCard = `{"key":"` + sampleKey + `",` + body + `}`

	for _, group := range []struct{ name, kind string }{{"questions", "question"}, {"tasks", "task"}} {
		t.Run(group.name, func(t *testing.T) {
			for _, tt := range []struct {
				tool, args, expected string
				failed               bool
			}{
				{"put", newCard, `"id":"13","kind":"` + group.kind + `"`, false},
				{"get", `{"key":"` + sampleKey + `"}`, `"id":"13","kind":"` + group.kind + `"`, false},
				{"put_many", `{"items":[{"id":"14",` + body + `},` + newCard + `]}`, `"id":"14","kind":"` + group.kind + `","text":"Q","tagId":"9","answers":[]},{"id":"13"`, false},
				{"put_many", `{"items":[]}`, `"items":[]`, false},
				{"update_many", `{"items":[{"id":"15","patch":{"text":"Q"}},{"id":"13","patch":{"text":"Q"}}]}`, `"id":"15","kind":"` + group.kind + `","text":"Q","tagId":"9","answers":[]},{"id":"13"`, false},
				{"update_many", `{"items":[]}`, `"items":[]`, false},
				{"update_many", `{"items":[{"id":"15","patch":{"text":"Q"}},{"id":"99","patch":{"text":"Q"}}]}`, `"itemIndex":1`, true},
			} {
				t.Run(tt.tool+" "+tt.args, func(t *testing.T) {
					reply, err := client.CallTool(ctx, &protocol.CallToolParams{Name: group.name + "_" + tt.tool, Arguments: json.RawMessage(tt.args)})
					if err != nil || reply.IsError != tt.failed {
						t.Fatalf("result = %+v, error = %v", reply, err)
					}

					content := reply.Content[0].(*protocol.TextContent).Text
					if !strings.Contains(content, tt.expected) {
						t.Fatalf("result = %s, expected %s", content, tt.expected)
					}
				})
			}
		})
	}
}
