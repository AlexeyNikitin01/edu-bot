package postgres_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	adaptermcp "bot/internal/adapters/mcp"
	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/ports"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPOAuthTelegramAccounts(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	exec(readUpMigration(t, "00008_mcp_access_tokens.sql"))
	exec(readUpMigration(t, "00009_mcp_oauth.sql"))
	seedCRUD(exec)
	exec("UPDATE users_questions SET user_id=22 WHERE question_id=2")
	exec("INSERT INTO questions (question, tag_id, is_task) VALUES ('задача А', 1, TRUE), ('задача Б', 2, TRUE)")
	exec("INSERT INTO answers (question_id, answer, is_correct) VALUES (3, 'да', TRUE), (4, 'да', TRUE)")
	exec("INSERT INTO users_questions (question_id, user_id) VALUES (3, 21), (4, 22)")

	cfg := config.MCPOAuth{
		ClientID: "edu-chatgpt", ClientSecret: strings.Repeat("secret", 8),
		RedirectURI: "https://chatgpt.com/connector_platform_oauth_redirect", BotUsername: "ExampleEduBot",
	}
	endpoint, _ := url.Parse("https://edu.example/mcp")
	store := postgres.NewMCPOAuth(conn)
	keys := catalog.NewMCPTokens(postgres.NewMCPTokens(conn))

	server := adaptermcp.NewHTTPServer().WithOAuth(adaptermcp.NewOAuth(cfg, endpoint, store))
	if err := adaptermcp.RegisterQuestionTools(server, catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Card)); err != nil {
		t.Fatal(err)
	}

	if err := adaptermcp.RegisterTaskTools(server, catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Task)); err != nil {
		t.Fatal(err)
	}

	handler := server.HTTPHandler(keys, endpoint)
	request := func(method, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()

		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}

		if cookie != nil {
			r.AddCookie(cookie)
		}

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int, contains string) {
		t.Helper()

		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("status %d, want %d with %q: %s", w.Code, status, contains, w.Body)
		}
	}

	challenge := request(http.MethodGet, "/mcp", nil, nil).Header().Get("WWW-Authenticate")
	if !strings.Contains(challenge, endpoint.Scheme+"://"+endpoint.Host+"/.well-known/oauth-protected-resource/mcp") {
		t.Fatalf("unexpected OAuth challenge: %s", challenge)
	}

	expect(request(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil, nil), http.StatusOK, endpoint.String())
	expect(request(http.MethodGet, "/.well-known/oauth-authorization-server", nil, nil), http.StatusOK, "S256")

	verifier := strings.Repeat("A", 43)
	pkce := sha256.Sum256([]byte(verifier))
	authorization := url.Values{
		"client_id": {cfg.ClientID}, "response_type": {"code"}, "redirect_uri": {cfg.RedirectURI},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(pkce[:])}, "code_challenge_method": {"S256"},
		"resource": {endpoint.String()}, "state": {"client-state"},
	}
	flowPattern := regexp.MustCompile(`name="flow" value="([^"]+)"`)
	newFlow := func() (string, *http.Cookie) {
		t.Helper()

		w := request(http.MethodGet, "/oauth/authorize?"+authorization.Encode(), nil, nil)
		expect(w, http.StatusOK, "https://t.me/ExampleEduBot?start="+ports.MCPOAuthTelegramPrefix)
		match := flowPattern.FindStringSubmatch(w.Body.String())

		cookies := w.Result().Cookies()
		if len(match) != 2 || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
			t.Fatal("login did not establish a secure browser session")
		}

		return match[1], cookies[0]
	}
	_, foreignCookie := newFlow()

	type credentials struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}

	tokens := func(w *httptest.ResponseRecorder) credentials {
		t.Helper()
		expect(w, http.StatusOK, ports.MCPOAuthScope)

		var result credentials
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Access == "" || result.Refresh == "" {
			t.Fatalf("missing OAuth credentials: %v", err)
		}

		return result
	}
	login := func(id learner.ID) credentials {
		t.Helper()

		flow, cookie := newFlow()
		digest := sha256.Sum256([]byte(flow))

		approval := "telegram-approval"
		if err := store.Bind(ctx, digest, sha256.Sum256([]byte(approval)), id); err != nil {
			t.Fatal(err)
		}

		if err := store.Bind(ctx, digest, sha256.Sum256([]byte("other")), 22); err != ports.ErrMCPOAuthGrant {
			t.Fatalf("flow could be bound twice: %v", err)
		}

		form := url.Values{"flow": {flow}, "approval": {approval}}
		expect(request(http.MethodPost, "/oauth/authorize", form, foreignCookie), http.StatusBadRequest, "Код неверный")
		w := request(http.MethodPost, "/oauth/authorize", form, cookie)
		expect(w, http.StatusSeeOther, "")
		expect(request(http.MethodPost, "/oauth/authorize", form, cookie), http.StatusBadRequest, "Код неверный")

		target, err := w.Result().Location()
		if err != nil || target.Host != "chatgpt.com" || target.Query().Get("state") != "client-state" ||
			target.Query().Get("iss") != "https://edu.example" {
			t.Fatalf("unexpected OAuth callback: %s (%v)", target, err)
		}

		exchange := url.Values{
			"grant_type": {"authorization_code"}, "code": {target.Query().Get("code")}, "client_id": {cfg.ClientID},
			"client_secret": {cfg.ClientSecret}, "redirect_uri": {cfg.RedirectURI},
			"resource": {"https://foreign.example/mcp"}, "code_verifier": {verifier},
		}
		expect(request(http.MethodPost, "/oauth/token", exchange, nil), http.StatusBadRequest, "invalid_target")
		exchange.Set("resource", endpoint.String())
		exchange.Set("code_verifier", strings.Repeat("B", 43))
		expect(request(http.MethodPost, "/oauth/token", exchange, nil), http.StatusBadRequest, "invalid_grant")
		exchange.Set("code_verifier", verifier)
		result := tokens(request(http.MethodPost, "/oauth/token", exchange, nil))
		expect(request(http.MethodPost, "/oauth/token", exchange, nil), http.StatusBadRequest, "invalid_grant")

		return result
	}
	first, second := login(21), login(22)

	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()

	connect := func(token string) (*mcp.ClientSession, error) {
		return mcp.NewClient(&mcp.Implementation{Name: "oauth-test"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: httpServer.URL + "/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
			HTTPClient: &http.Client{Transport: bearerTransport{token: token}},
		}, nil)
	}
	for _, sample := range []struct{ token, own, other, task, otherTask string }{
		{first.Access, "1", "2", "3", "4"},
		{second.Access, "2", "1", "4", "3"},
	} {
		session, err := connect(sample.token)
		if err != nil {
			t.Fatal(err)
		}

		list, err := session.ListTools(ctx, nil)
		if err != nil || len(list.Tools) == 0 || list.Tools[0].Meta["securitySchemes"] == nil {
			t.Fatalf("missing OAuth tool metadata: %v", err)
		}

		for _, action := range []struct {
			name string
			args map[string]any
			fail bool
		}{
			{"questions_get", map[string]any{"id": sample.own}, false},
			{"questions_get", map[string]any{"id": sample.other}, true},
			{"questions_update", map[string]any{"id": sample.other, "patch": map[string]any{"text": "чужие данные"}}, true},
			{"questions_delete", map[string]any{"id": sample.other}, true},
			{"tasks_get", map[string]any{"id": sample.task}, false},
			{"tasks_get", map[string]any{"id": sample.otherTask}, true},
		} {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: action.name, Arguments: action.args})
			if err != nil || result.IsError != action.fail {
				t.Fatalf("%s: unexpected result %v, error %v", action.name, result, err)
			}
		}

		for tool, own := range map[string]string{"questions_all": sample.own, "tasks_all": sample.task} {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{}})
			if err != nil || result.IsError {
				t.Fatalf("%s: unexpected result %v, error %v", tool, result, err)
			}

			items := result.StructuredContent.(map[string]any)["items"].([]any)
			if len(items) != 1 || items[0].(map[string]any)["id"] != own {
				t.Fatalf("%s: expected only item %s, got %v", tool, own, items)
			}
		}

		_ = session.Close()
	}

	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {first.Refresh}, "client_id": {cfg.ClientID}, "client_secret": {cfg.ClientSecret}}

	exec("UPDATE mcp_oauth_grants SET access_expires_at = now() WHERE learner_id = 21")

	if session, err := connect(first.Access); err == nil {
		_ = session.Close()

		t.Fatal("accepted expired access token")
	}

	rotated := tokens(request(http.MethodPost, "/oauth/token", refresh, nil))
	expect(request(http.MethodPost, "/oauth/token", refresh, nil), http.StatusBadRequest, "invalid_grant")

	if err := keys.Revoke(ctx, 21); err != nil {
		t.Fatal(err)
	}

	if session, err := connect(rotated.Access); err == nil {
		_ = session.Close()

		t.Fatal("accepted revoked access token")
	}

	refresh.Set("refresh_token", rotated.Refresh)
	expect(request(http.MethodPost, "/oauth/token", refresh, nil), http.StatusBadRequest, "invalid_grant")

	session, err := connect(second.Access)
	if err != nil {
		t.Fatalf("revoking first account affected second: %v", err)
	}

	_ = session.Close()
}
