package mcp

import (
	"encoding/json"
	"testing"

	"bot/internal/application/catalog"
	"bot/internal/domain/question"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPTaskTools(t *testing.T) {
	ctx := t.Context()

	auth, err := OpenSession(ctx, 42, catalog.NewMCPAccess(&mcpTestFinder{}))
	if err != nil {
		t.Fatal(err)
	}

	s := NewServer(auth)
	task := question.State{ID: 12, Kind: question.Task, TagID: 9, Text: "2+2?", Answers: []question.Answer{{ID: 5, Text: "4", Correct: true}}}

	if err := RegisterTaskTools(s, cardToolsStub{card: task}); err != nil {
		t.Fatal(err)
	}

	if err := RegisterQuestionTools(s, cardToolsStub{card: question.State{ID: 11, Kind: question.Card}}); err != nil {
		t.Fatal(err)
	}

	session := connectCardTestClient(t, s)

	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 16 {
		t.Fatalf("unexpected tools: %v, %v", list, err)
	}

	for _, tt := range []struct {
		name, tool, args, text, code string
	}{
		{"create without prefix", "tasks_create", `{"text":"2+2?","tagId":"9","answers":[{"text":"4","correct":true}]}`, "2+2?", ""},
		{"read", "tasks_get", `{"id":"12"}`, "2+2?", ""},
		{"list", "tasks_all", `{"tagId":"9","afterId":"3","limit":1}`, "2+2?", ""},
		{"patch keeps kind", "tasks_update", `{"id":"12","patch":{"text":"Сколько будет 2+2?"}}`, "Сколько будет 2+2?", ""},
		{"delete", "tasks_delete", `{"id":"12"}`, "", ""},
		{"question through tasks", "tasks_get", `{"id":"11"}`, "", "not_found"},
		{"task through questions", "questions_get", `{"id":"12"}`, "", "not_found"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reply, err := session.CallTool(ctx, &protocol.CallToolParams{Name: tt.tool, Arguments: json.RawMessage(tt.args)})
			if err != nil || reply.IsError != (tt.code != "") {
				t.Fatalf("result = %+v, error = %v", reply, err)
			}

			raw := []byte(reply.Content[0].(*protocol.TextContent).Text)

			var result struct {
				Card Card
				cardListResult
				cardDeleteResult
				errorPayload
			}

			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}

			switch {
			case tt.code != "":
				if result.Error.Code != tt.code {
					t.Fatalf("error = %s, want %s", result.Error.Code, tt.code)
				}
			case tt.tool == "tasks_delete":
				if result.ID != "12" || !result.Deleted {
					t.Fatalf("delete result: %+v", result.cardDeleteResult)
				}
			default:
				card := result.Card

				if tt.tool == "tasks_all" {
					if len(result.Items) != 1 || result.NextAfterID != "12" {
						t.Fatalf("unexpected page: %+v", result.cardListResult)
					}

					card = result.Items[0]
				}

				if card.ID != "12" || card.Kind != "task" || card.Text != tt.text || len(card.Answers) != 1 || card.Answers[0].Text != "4" {
					t.Fatalf("unexpected task: %+v", card)
				}
			}
		})
	}
}
