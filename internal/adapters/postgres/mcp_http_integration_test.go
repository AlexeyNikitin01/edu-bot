package postgres_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	adaptermcp "bot/internal/adapters/mcp"
	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/domain/question"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSharedMCPHTTP(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	exec(readUpMigration(t, "00008_mcp_access_tokens.sql"))
	exec(readUpMigration(t, "00009_mcp_oauth.sql"))
	seedCRUD(exec)
	exec("UPDATE users_questions SET user_id=22 WHERE question_id=2")

	tokens := catalog.NewMCPTokens(postgres.NewMCPTokens(conn))
	issue := func(id learner.ID) string {
		t.Helper()

		token, err := tokens.Issue(ctx, id)
		if err != nil {
			t.Fatal(err)
		}

		return token
	}

	firstKey, secondKey := issue(21), issue(22)
	if firstKey == secondKey {
		t.Fatal("учётные записи получили одинаковые ключи")
	}

	questions := catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Card)

	server := adaptermcp.NewHTTPServer()
	if err := adaptermcp.RegisterQuestionTools(server, questions); err != nil {
		t.Fatal(err)
	}

	endpoint := &url.URL{Scheme: "https", Host: "edu.example", Path: "/mcp"}

	httpServer := httptest.NewServer(server.HTTPHandler(tokens, endpoint))
	defer httpServer.Close()

	connect := func(token string) *mcp.ClientSession {
		t.Helper()

		client := mcp.NewClient(&mcp.Implementation{Name: "scope-test"}, nil)

		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:             httpServer.URL + "/mcp",
			DisableStandaloneSSE: true,
			MaxRetries:           -1,
			HTTPClient:           &http.Client{Transport: bearerTransport{token: token}},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = session.Close() })

		return session
	}
	first, second := connect(firstKey), connect(secondKey)
	check := func(session *mcp.ClientSession, name string, args map[string]any, errorCode string) map[string]any {
		t.Helper()

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}

		payload := result.StructuredContent.(map[string]any)
		if errorCode == "" {
			if result.IsError {
				t.Fatalf("%s: %v", name, payload)
			}
		} else if details, ok := payload["error"].(map[string]any); !result.IsError || !ok || details["code"] != errorCode {
			t.Fatalf("%s: expected %s, got %v", name, errorCode, payload)
		}

		return payload
	}

	for _, tt := range []struct {
		client     *mcp.ClientSession
		own, other string
	}{{first, "1", "2"}, {second, "2", "1"}} {
		result := check(tt.client, "questions_all", map[string]any{}, "")

		items := result["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != tt.own {
			t.Fatalf("unexpected collection: %v", items)
		}

		check(tt.client, "questions_get", map[string]any{"id": tt.own}, "")
		check(tt.client, "questions_get", map[string]any{"id": tt.other}, "not_found")
		check(tt.client, "questions_update", map[string]any{"id": tt.other, "patch": map[string]any{"text": "чужие данные"}}, "not_found")
		check(tt.client, "questions_delete", map[string]any{"id": tt.other}, "not_found")
		check(tt.client, "questions_all", map[string]any{"learnerId": "22"}, "invalid_argument")
	}

	assertStatus := func(token, origin string, expected int) {
		t.Helper()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/mcp", nil)
		if err != nil {
			t.Fatal(err)
		}

		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		if origin != "" {
			req.Header.Set("Origin", origin)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != expected {
			t.Fatalf("HTTP status = %d, want %d", resp.StatusCode, expected)
		}
	}
	assertStatus("", "", http.StatusUnauthorized)
	assertStatus(firstKey, "https://foreign.example", http.StatusForbidden)

	rotated := issue(21)

	assertStatus(firstKey, "", http.StatusUnauthorized)
	check(connect(rotated), "questions_get", map[string]any{"id": "1"}, "")

	if err := tokens.Revoke(ctx, 21); err != nil {
		t.Fatal(err)
	}

	assertStatus(rotated, "", http.StatusUnauthorized)
	check(second, "questions_get", map[string]any{"id": "2"}, "")
	exec("UPDATE mcp_access_tokens SET expires_at=now()-INTERVAL '1 second' WHERE learner_id=22")
	assertStatus(secondKey, "", http.StatusUnauthorized)
	secondKey = issue(22)

	exec("UPDATE users SET block=true WHERE tg_user_id=22")
	assertStatus(secondKey, "", http.StatusUnauthorized)

	if _, err := tokens.Issue(ctx, 22); !errors.Is(err, catalog.ErrMCPUnauthorized) {
		t.Fatal("заблокированный пользователь смог получить ключ")
	}
}

type bearerTransport struct{ token string }

func (t bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	request := req.Clone(req.Context())
	request.Header.Set("Authorization", "Bearer "+t.token)

	return http.DefaultTransport.RoundTrip(request)
}
