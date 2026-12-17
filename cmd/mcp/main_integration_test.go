package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"bot/migrations"

	"github.com/lib/pq"
	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"
)

func TestMCPStdioIntegration(t *testing.T) {
	dsn := os.Getenv("TG_BOT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("укажите TG_BOT_TEST_POSTGRES_DSN для отдельной тестовой базы")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	dsn, db := prepareStdioMCPDatabase(t, ctx, dsn)
	dir := t.TempDir()

	binary := filepath.Join(dir, "edu-mcp")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}

	build := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build edu-mcp: %v\n%s", err, out)
	}

	type account struct {
		token, version, tag, foreignID string
		id                             int64
	}

	accounts := []account{
		{version: "2025-11-25", id: 21, tag: "1", foreignID: "2"},
		{version: "2026-07-28", id: 22, tag: "2", foreignID: "1"},
	}

	var credentials strings.Builder
	credentials.WriteString("credentials:\n")

	for i := range accounts {
		var randomBytes [32]byte
		if _, err := rand.Read(randomBytes[:]); err != nil {
			t.Fatal(err)
		}

		accounts[i].token = hex.EncodeToString(randomBytes[:])
		digest := sha256.Sum256([]byte(accounts[i].token))
		fmt.Fprintf(&credentials, "  - learner_id: %q\n    token_sha256: %q\n", fmt.Sprint(accounts[i].id), fmt.Sprintf("%x", digest))
	}

	credentialPath := filepath.Join(dir, "credentials.yml")
	if err := os.WriteFile(credentialPath, []byte(credentials.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	newCommand := func(token, metrics string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary)

		cmd.Env = append(os.Environ(),
			"MCP_POSTGRES_DSN="+dsn, "MCP_CREDENTIALS_FILE="+credentialPath, "MCP_ACCESS_TOKEN="+token,
			"TELEMETRY_METRICS_ADDR="+metrics, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=",
		)

		return cmd
	}

	t.Run("unknown token uses stderr only", func(t *testing.T) {
		badToken := strings.Repeat("0", 64)
		cmd := newCommand(badToken, "")

		var stdout, stderr bytes.Buffer

		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err == nil || stdout.Len() != 0 || !strings.Contains(stderr.String(), "доступ к MCP не подтверждён") ||
			strings.Contains(stderr.String(), badToken) {
			t.Fatalf("rejected process: %v, stdout=%q, stderr=%q", err, &stdout, &stderr)
		}
	})

	for _, learner := range accounts {
		t.Run(learner.version, func(t *testing.T) {
			metrics := availableMCPMetricsAddr(t)
			cmd := newCommand(learner.token, metrics)

			var stderr bytes.Buffer

			cmd.Stderr = &stderr
			client := protocol.NewClient(&protocol.Implementation{Name: "acceptance", Version: "1"}, nil)

			session, err := client.Connect(ctx, &protocol.CommandTransport{Command: cmd}, &protocol.ClientSessionOptions{ProtocolVersion: learner.version})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = session.Close() })

			if got := session.InitializeResult(); got == nil || got.ProtocolVersion != learner.version {
				t.Fatalf("negotiated %+v, want %s", got, learner.version)
			}

			tools, err := session.ListTools(ctx, nil)
			if err != nil || len(tools.Tools) != 17 {
				t.Fatalf("tools = %+v, %v", tools, err)
			}

			for _, tool := range tools.Tools {
				if tool.InputSchema == nil || tool.OutputSchema == nil || tool.Annotations == nil {
					t.Errorf("missing schema or annotations for %s", tool.Name)
				}
			}

			limiter := rate.NewLimiter(15, 1)
			call := func(t *testing.T, name string, args any, wantCode string, wantIndex *int) stdioCardResult {
				t.Helper()

				if err := limiter.Wait(ctx); err != nil {
					t.Fatal(err)
				}

				reply, err := session.CallTool(ctx, &protocol.CallToolParams{Name: name, Arguments: args})
				if err != nil || reply.IsError != (wantCode != "") {
					t.Fatalf("%s returned %+v, %v", name, reply, err)
				}

				var result stdioCardResult

				raw, err := json.Marshal(reply.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}

				if err := json.Unmarshal(raw, &result); err != nil {
					t.Fatal(err)
				}

				if result.Error.Code != wantCode || (result.Error.ItemIndex == nil) != (wantIndex == nil) ||
					wantIndex != nil && *result.Error.ItemIndex != *wantIndex {
					t.Fatalf("%s returned %s, want %q at %v", name, raw, wantCode, wantIndex)
				}

				return result
			}

			for _, group := range []string{"questions", "tasks"} {
				t.Run(group, func(t *testing.T) {
					runStdioMCPCardCycle(t, call, group, learner.tag)
				})
			}

			tagArgs := map[string]any{
				"name": "История " + learner.tag,
				"question": map[string]any{
					"text":    "Первый вопрос",
					"answers": []map[string]any{{"text": "Ответ", "correct": true}},
				},
			}

			created := call(t, "tags_create", tagArgs, "", nil)
			if created.Tag.ID == "" || created.Tag.ID != created.Card.TagID || created.Tag.Name != tagArgs["name"] {
				t.Fatalf("tags_create returned %+v", created)
			}

			later := call(t, "questions_all", map[string]string{"tagId": created.Tag.ID}, "", nil)
			if len(later.Items) != 1 || later.Items[0] != created.Card {
				t.Fatalf("first question was not visible in its tag: %+v", later.Items)
			}

			call(t, "tags_create", tagArgs, "conflict", nil)
			call(t, "tags_create", map[string]any{"name": " ", "question": tagArgs["question"]}, "invalid_argument", nil)
			call(t, "questions_get", map[string]string{"id": learner.foreignID}, "not_found", nil)
			call(t, "questions_delete", map[string]string{"id": learner.foreignID}, "not_found", nil)
			assertStdioMCPMetrics(t, ctx, metrics)

			if _, err := db.ExecContext(ctx, "UPDATE users SET block=true WHERE tg_user_id=$1", learner.id); err != nil {
				t.Fatal(err)
			}

			call(t, "questions_all", map[string]string{}, "unauthorized", nil)

			if err := session.Close(); err != nil || cmd.ProcessState == nil || !cmd.ProcessState.Success() || stderr.Len() != 0 {
				t.Fatalf("process did not exit cleanly at EOF: %v, stderr=%q", err, &stderr)
			}
		})
	}
}

type stdioCard struct {
	ID, Text string
	TagID    string
}

type stdioCardResult struct {
	Card  stdioCard
	Items []stdioCard
	Tag   struct{ ID, Name string }
	Error struct {
		Code      string
		ItemIndex *int
	}
}

func runStdioMCPCardCycle(t *testing.T, call func(*testing.T, string, any, string, *int) stdioCardResult, group, tag string) {
	t.Helper()

	writeArgs := func(text string) map[string]any {
		return map[string]any{"text": text, "tagId": tag, "answers": []map[string]any{{"text": "test answer", "correct": true}}}
	}
	invoke := func(action string, args any) stdioCardResult {
		return call(t, group+"_"+action, args, "", nil)
	}
	assertCard := func(selector map[string]string, id, text string) {
		t.Helper()

		if got := invoke("get", selector).Card; got.ID != id || got.Text != text {
			t.Fatalf("get %v returned %+v, want %s %q", selector, got, id, text)
		}
	}

	first := invoke("create", writeArgs("created")).Card
	id := map[string]string{"id": first.ID}
	assertCard(id, first.ID, "created")
	invoke("update", map[string]any{"id": first.ID, "patch": map[string]string{"text": "patched"}})
	assertCard(id, first.ID, "patched")

	key := "95ff18b4-881f-45a9-9f33-e552210f480b"
	if group == "tasks" {
		key = "cf57da81-086d-4c96-b009-0c7fb30ca110"
	}

	keySelector := map[string]string{"key": key}
	put := writeArgs("keyed")
	put["key"] = key
	second := invoke("put", put).Card
	assertCard(keySelector, second.ID, "keyed")

	put["text"] = "replaced"
	invoke("put", put)
	assertCard(keySelector, second.ID, "replaced")

	patch := func(id, text string) map[string]any {
		return map[string]any{"id": id, "patch": map[string]string{"text": text}}
	}
	batch := func(items ...map[string]any) map[string][]map[string]any {
		if items == nil {
			items = []map[string]any{}
		}

		return map[string][]map[string]any{"items": items}
	}

	if items := invoke("update_many", batch(patch(second.ID, "batch second"), patch(first.ID, "batch first"))).Items; len(items) != 2 || items[0].ID != second.ID || items[1].ID != first.ID {
		t.Fatalf("update_many returned %+v", items)
	}

	assertCard(id, first.ID, "batch first")
	assertCard(keySelector, second.ID, "batch second")
	invoke("update_many", batch())
	call(t, group+"_update_many", batch(patch(first.ID, "discarded"), patch(first.ID, "duplicate")), "conflict", new(1))
	call(t, group+"_update_many", batch(patch(first.ID, "discarded"), patch("99999", "missing")), "not_found", new(1))
	assertCard(id, first.ID, "batch first")

	newKey := "a897d499-9286-4b9d-9e45-947ed135bd80"
	if group == "tasks" {
		newKey = "d360cbbb-3b1a-4aeb-9869-3e8b183ad099"
	}

	create, replace := writeArgs("batch new"), writeArgs("batch replacement")
	create["key"], replace["id"] = newKey, first.ID

	items := invoke("put_many", batch(create, replace)).Items
	if len(items) != 2 || items[1].ID != first.ID {
		t.Fatalf("put_many returned %+v", items)
	}

	assertCard(map[string]string{"key": newKey}, items[0].ID, "batch new")
	assertCard(id, first.ID, "batch replacement")
	invoke("put_many", batch())
	call(t, group+"_put_many", batch(create, create), "conflict", new(1))

	invalid := writeArgs("missing")
	invalid["id"] = "99999"
	replace["text"] = "discarded"
	call(t, group+"_put_many", batch(replace, invalid), "not_found", new(1))
	assertCard(id, first.ID, "batch replacement")

	invoke("delete", id)
	call(t, group+"_get", id, "not_found", nil)

	for _, card := range invoke("all", map[string]string{"tagId": tag}).Items {
		if card.ID == first.ID {
			t.Fatal("deleted card was listed")
		}
	}

	for _, action := range []string{"create", "get", "all", "update", "put", "delete", "update_many", "put_many"} {
		call(t, group+"_"+action, map[string]string{"learnerId": "43"}, "invalid_argument", nil)
	}
}

func prepareStdioMCPDatabase(t *testing.T, ctx context.Context, dsn string) (string, *sql.DB) {
	t.Helper()

	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		var err error

		dsn, err = pq.ParseURL(dsn)
		if err != nil {
			t.Fatal(err)
		}
	}

	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = admin.Close() })

	schema := fmt.Sprintf("tg_bot_mcp_stdio_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})

	dsn += " search_path=" + schema

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (tg_user_id, chat_id) VALUES (21,21),(22,22);
		INSERT INTO tags (tag) VALUES ('first'),('second');
		INSERT INTO questions (question,tag_id) VALUES ('first fixture',1),('second fixture',2);
		INSERT INTO answers (question_id,answer,is_correct) VALUES (1,'first answer',true),(2,'second answer',true);
		INSERT INTO users_questions (question_id,user_id) VALUES (1,21),(2,22);
	`); err != nil {
		t.Fatal(err)
	}

	return dsn, db
}

func availableMCPMetricsAddr(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	return listener.Addr().String()
}

func assertStdioMCPMetrics(t *testing.T, ctx context.Context, addr string) {
	t.Helper()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	body := new(bytes.Buffer)
	if _, err := body.ReadFrom(response.Body); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("metrics returned status %d, %v", response.StatusCode, err)
	}

	for _, kind := range []string{"question", "task"} {
		for _, action := range []string{"create", "get", "all", "update", "put", "delete", "update_many", "put_many"} {
			for _, outcome := range []string{"success", "error"} {
				labels := fmt.Sprintf(`{operation="mcp.%s.%s",outcome="%s"}`, kind, action, outcome)
				if !strings.Contains(body.String(), "tg_bot_operations_total"+labels) ||
					!strings.Contains(body.String(), "tg_bot_operation_duration_seconds_count"+labels) {
					t.Errorf("missing metric for %s", labels)
				}
			}
		}
	}

	if strings.Contains(body.String(), "test answer") || strings.Contains(body.String(), "learnerId") {
		t.Fatal("metrics contain private values")
	}
}
