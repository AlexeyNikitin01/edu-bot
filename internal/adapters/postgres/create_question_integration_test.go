package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"bot/internal/adapters/postgres"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"github.com/lib/pq"
)

func openCommitted(t *testing.T) (context.Context, *sql.DB, *sql.Conn, string, func(string)) {
	t.Helper()
	return openCommittedCounted(t, nil)
}

func openCommittedCounted(t *testing.T, counter *queryCount) (context.Context, *sql.DB, *sql.Conn, string, func(string)) {
	t.Helper()
	dsn := os.Getenv("TG_BOT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("укажите TG_BOT_TEST_POSTGRES_DSN для отдельной тестовой базы")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(countedConnector{Connector: connector, counter: counter})
	t.Cleanup(func() { _ = db.Close() })
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	schema := pq.QuoteIdentifier(fmt.Sprintf("tg_bot_create_%d", time.Now().UnixNano()))
	exec := func(statement string) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	t.Cleanup(func() { _, _ = conn.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	exec("SET search_path TO " + schema)
	migrations, err := filepath.Glob("../../../migrations/postgres/*.up.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("миграции: %v", err)
	}
	for _, path := range migrations {
		sqlFile, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sqlFile))
	}
	return ctx, db, conn, schema, exec
}

func TestCreateQuestionAtomic(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	exec("INSERT INTO users (tg_user_id, chat_id) VALUES (21, 21)")
	exec("ALTER TABLE answers ADD CHECK (answer <> 'отказ записи')")
	writer := postgres.NewQuestionWriter(conn, nil)
	for _, tt := range []struct {
		tag, answer string
		fail        bool
	}{
		{"Откат", "отказ записи", true}, {"Go", "ответ", false},
	} {
		t.Run(tt.tag, func(t *testing.T) {
			err := writer.Create(ctx, tt.tag, func(id int64) (question.State, progress.State, error) {
				q, err := question.NewAggregate(id, "ЗАДАЧА: сумма", []string{"правильный", tt.answer})
				if err != nil {
					return question.State{}, progress.State{}, err
				}
				state, err := progress.Initial(21, time.Now())
				return q.State(), state, err
			})
			if (err != nil) != tt.fail {
				t.Fatalf("ошибка: %v", err)
			}
			var counts [4]int
			err = conn.QueryRowContext(ctx, `SELECT
				(SELECT count(*) FROM tags),
				(SELECT count(*) FROM questions WHERE is_task),
				(SELECT count(*) FROM answers),
				(SELECT count(*) FROM users_questions WHERE user_id = 21 AND is_edu AND time_repeat > now())`).Scan(&counts[0], &counts[1], &counts[2], &counts[3])
			if err != nil || tt.fail && counts != [4]int{} || !tt.fail && counts != [4]int{1, 1, 2, 1} {
				t.Fatalf("записи %+v, ошибка %v", counts, err)
			}
		})
	}
}
