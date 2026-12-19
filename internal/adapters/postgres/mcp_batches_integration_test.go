package postgres_test

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

const (
	firstMCPKey  = "95ff18b4-881f-45a9-9f33-e552210f480b"
	secondMCPKey = "cf57da81-086d-4c96-b009-0c7fb30ca110"
	thirdMCPKey  = "a897d499-9286-4b9d-9e45-947ed135bd80"
	fourthMCPKey = "d360cbbb-3b1a-4aeb-9869-3e8b183ad099"
)

func mcpPut(id int64, key, text string) catalog.CardPut {
	return catalog.CardPut{
		Target: ports.QuestionCriteria{ID: id, ClientKey: key},
		State:  question.State{TagID: 1, Text: text, Answers: []question.Answer{{Text: "да", Correct: true}}},
	}
}

func TestMCPBatchesIntegration(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	exec("INSERT INTO users_questions(question_id,user_id) VALUES (1,22)")
	execMCPKeys(t, exec)

	store := postgres.NewQuestionCRUD(conn)
	scope := ports.CRUDScope{LearnerID: 21}
	cards := catalog.NewMCPCardService(store, question.Card)
	tasks := catalog.NewMCPCardService(store, question.Task)

	created, err := cards.Put(ctx, scope, mcpPut(0, firstMCPKey, "создан"))
	if err != nil || created.ID <= 2 {
		t.Fatalf("new card = %+v, error = %v", created, err)
	}

	exec("UPDATE users_questions SET total_serial=9 WHERE question_id>2")

	saved, err := cards.Put(ctx, scope, mcpPut(0, firstMCPKey, "заменён"))
	if err != nil || saved.ID != created.ID || saved.Text != "заменён" || len(saved.Answers) != 1 {
		t.Fatalf("replaced card = %+v, error = %v", saved, err)
	}

	var progress int
	if err := conn.QueryRowContext(ctx, "SELECT total_serial FROM users_questions WHERE question_id=$1 AND user_id=21", saved.ID).Scan(&progress); err != nil || progress != 9 {
		t.Fatalf("progress = %d, error = %v", progress, err)
	}

	mixed, err := cards.PutMany(ctx, scope, []catalog.CardPut{mcpPut(0, secondMCPKey, "новый"), mcpPut(saved.ID, "", "по ID")})
	if err != nil || len(mixed) != 2 || mixed[0].Text != "новый" || mixed[1].ID != saved.ID {
		t.Fatalf("mixed batch = %+v, error = %v", mixed, err)
	}

	patched, err := cards.UpdateMany(ctx, scope, []catalog.CardPatch{
		{State: question.State{ID: mixed[0].ID, Text: "второй"}, Fields: ports.QuestionText},
		{State: question.State{ID: saved.ID, Text: "первый"}, Fields: ports.QuestionText},
	})
	if err != nil || len(patched) != 2 || patched[0].ID != mixed[0].ID || patched[1].Text != "первый" || patched[1].Answers[0].ID != mixed[1].Answers[0].ID {
		t.Fatalf("patch batch = %+v, error = %v", patched, err)
	}

	bad := mcpPut(0, secondMCPKey, "отказ")
	bad.State.Answers[0].ID = patched[1].Answers[0].ID

	for _, tt := range []struct {
		name  string
		items []catalog.CardPut
		want  error
	}{
		{"duplicate ID", []catalog.CardPut{mcpPut(saved.ID, "", "нет"), mcpPut(saved.ID, "", "нет")}, ports.ErrCRUDConflict},
		{"duplicate ID and UUID", []catalog.CardPut{mcpPut(saved.ID, "", "нет"), mcpPut(0, firstMCPKey, "нет")}, ports.ErrCRUDConflict},
		{"duplicate UUID", []catalog.CardPut{mcpPut(0, firstMCPKey, "нет"), mcpPut(0, firstMCPKey, "нет")}, ports.ErrCRUDConflict},
		{"foreign answer rolls back batch", []catalog.CardPut{mcpPut(saved.ID, "", "не сохранится"), bad}, question.ErrInvalidQuestion},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := cards.PutMany(ctx, scope, tt.items)

			var item *ports.CRUDItemError
			if !errors.Is(err, tt.want) || !errors.As(err, &item) || item.Index != 1 {
				t.Fatalf("error = %v, want %v on item 1", err, tt.want)
			}
		})
	}

	foreignAnswer := question.Answer{ID: patched[1].Answers[0].ID, Text: "чужой", Correct: true}

	_, err = cards.UpdateMany(ctx, scope, []catalog.CardPatch{
		{State: question.State{ID: saved.ID, Text: "откатить"}, Fields: ports.QuestionText},
		{State: question.State{ID: mixed[0].ID, Answers: []question.Answer{foreignAnswer}}, Fields: ports.QuestionAnswers},
	})

	var failed *ports.CRUDItemError

	if !errors.Is(err, question.ErrInvalidQuestion) || !errors.As(err, &failed) || failed.Index != 1 {
		t.Fatalf("update rollback = %v, want invalid answer at index 1", err)
	}

	after, err := cards.Get(ctx, scope, ports.QuestionCriteria{ClientKey: firstMCPKey})
	if err != nil || after.Text != "первый" || after.Answers[0].ID != patched[1].Answers[0].ID {
		t.Fatalf("rollback card = %+v, error = %v", after, err)
	}

	counts := func() [4]int {
		var values [4]int

		err := conn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM questions), (SELECT count(*) FROM answers),
			(SELECT count(*) FROM users_questions), (SELECT count(*) FROM mcp_card_keys)`).Scan(&values[0], &values[1], &values[2], &values[3])
		if err != nil {
			t.Fatal(err)
		}

		return values
	}

	before := counts()
	invalidNew := mcpPut(0, fourthMCPKey, "ответ другой карточки")
	invalidNew.State.Answers[0].ID = after.Answers[0].ID

	_, err = cards.PutMany(ctx, scope, []catalog.CardPut{mcpPut(0, thirdMCPKey, "откатить"), invalidNew})

	if !errors.Is(err, question.ErrInvalidQuestion) || !errors.As(err, &failed) || failed.Index != 1 || counts() != before {
		t.Fatalf("create rollback: error = %v, counts before = %v, counts after = %v", err, before, counts())
	}

	if _, err := tasks.Put(ctx, scope, mcpPut(0, firstMCPKey, "иной вид")); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("wrong kind = %v", err)
	}

	other, err := tasks.Put(ctx, ports.CRUDScope{LearnerID: 22}, mcpPut(0, firstMCPKey, "отдельная задача"))
	if err != nil || other.ID == created.ID || other.Kind != question.Task {
		t.Fatalf("other scope card = %+v, error = %v", other, err)
	}

	isolated, err := tasks.Get(ctx, ports.CRUDScope{LearnerID: 22}, ports.QuestionCriteria{ClientKey: firstMCPKey})
	if err != nil || isolated.ID != other.ID {
		t.Fatalf("other scope key = %+v, error = %v", isolated, err)
	}

	if err := cards.Delete(ctx, scope, created.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := cards.Put(ctx, scope, mcpPut(0, firstMCPKey, "восстановить")); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("deleted alias = %v", err)
	}
}

const mcpPutProcessSchema = "TG_BOT_MCP_TEST_PUT_SCHEMA"

func TestMCPBatchConcurrency(t *testing.T) {
	if schema := os.Getenv(mcpPutProcessSchema); schema != "" {
		runMCPPutProcess(t, schema)
		return
	}

	ctx, db, conn, schema, execSQL := openCommitted(t)
	seedCRUD(execSQL)
	execMCPKeys(t, execSQL)

	other, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer other.Close()

	if _, err := other.ExecContext(ctx, "SET search_path TO "+schema); err != nil {
		t.Fatal(err)
	}

	services := []catalog.MCPCardService{
		catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Task),
		catalog.NewMCPCardService(postgres.NewQuestionCRUD(other), question.Task),
	}
	scope := ports.CRUDScope{LearnerID: 21}

	type processResult struct {
		output []byte
		err    error
	}

	outputs := make(chan processResult, 2)

	for range 2 {
		go func() {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPBatchConcurrency$", "-test.v")

			cmd.Env = append(os.Environ(), mcpPutProcessSchema+"="+schema)

			output, err := cmd.CombinedOutput()
			outputs <- processResult{output: output, err: err}
		}()
	}

	a, b := <-outputs, <-outputs
	initial, err := services[0].Get(ctx, scope, ports.QuestionCriteria{ClientKey: firstMCPKey})

	marker := fmt.Sprintf("MCP card ID: %d\n", initial.ID)
	if err != nil || initial.ID <= 2 || a.err != nil || b.err != nil ||
		!strings.Contains(string(a.output), marker) || !strings.Contains(string(b.output), marker) {
		t.Fatalf("concurrent puts: %s (%v), %s (%v), get: %v", a.output, a.err, b.output, b.err, err)
	}

	id := initial.ID
	done := make(chan error, 2)

	go func() {
		_, err := services[0].UpdateMany(ctx, scope, []catalog.CardPatch{{State: question.State{ID: id, Text: "другой текст"}, Fields: ports.QuestionText}})
		done <- err
	}()
	go func() {
		_, err := services[1].Update(ctx, scope, question.State{ID: id, TagID: 2}, ports.QuestionTag)
		done <- err
	}()

	if a, b := <-done, <-done; a != nil || b != nil {
		t.Fatalf("concurrent patches: %v, %v", a, b)
	}

	saved, err := services[0].Get(ctx, scope, ports.QuestionCriteria{ClientKey: firstMCPKey})
	if err != nil || saved.Text != "другой текст" || saved.TagID != 2 || saved.Kind != question.Task || len(saved.Answers) != 1 {
		t.Fatalf("task after patches = %+v, error = %v", saved, err)
	}

	deleted := make(chan error, 1)
	go func() { deleted <- services[0].Delete(ctx, scope, id) }()

	_, updateErr := services[1].Update(ctx, scope, question.State{ID: id, Text: "без восстановления"}, ports.QuestionText)

	if err := <-deleted; err != nil || updateErr != nil && !errors.Is(updateErr, ports.ErrCRUDNotFound) {
		t.Fatalf("concurrent deletion: %v, update: %v", err, updateErr)
	}

	if _, err := services[1].Get(ctx, scope, ports.QuestionCriteria{ClientKey: firstMCPKey}); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("deleted task = %v", err)
	}
}

func runMCPPutProcess(t *testing.T, schema string) {
	t.Helper()

	ctx := t.Context()

	db, err := sql.Open("postgres", os.Getenv("TG_BOT_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SELECT set_config('search_path', $1, false)", schema); err != nil {
		t.Fatal(err)
	}

	service := catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Task)

	card, err := service.Put(ctx, ports.CRUDScope{LearnerID: 21}, mcpPut(0, firstMCPKey, "одна задача"))
	if err != nil {
		t.Fatal(err)
	}

	fmt.Printf("MCP card ID: %d\n", card.ID)
}

func execMCPKeys(t *testing.T, exec func(string)) {
	t.Helper()

	content, err := os.ReadFile("../../../migrations/postgres/00006_mcp_card_keys.sql")
	if err != nil {
		t.Fatal(err)
	}

	up, _, _ := strings.Cut(string(content), "-- +goose Down")
	exec(up)
}
