package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bot/internal/adapters/sqlite"
	"bot/migrations"

	"github.com/lib/pq"
)

func TestCopyDatabaseTagAudio(t *testing.T) {
	dsn := os.Getenv("TG_BOT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("укажите TG_BOT_TEST_POSTGRES_DSN для отдельной тестовой базы")
	}

	if strings.Contains(dsn, "://") {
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
	defer admin.Close()

	for _, tt := range []struct {
		name string
		rows int
	}{
		{name: "настройка переносится", rows: 1},
		{name: "старая схема без настройки"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()

			schema := fmt.Sprintf("tg_bot_copy_audio_%d", time.Now().UnixNano())
			if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
					t.Error(err)
				}
			})

			source, err := sql.Open("postgres", dsn+" search_path="+schema)
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()

			if err := migrations.Up(ctx, source); err != nil {
				t.Fatal(err)
			}

			if _, err := source.ExecContext(ctx, `
				INSERT INTO users (tg_user_id, chat_id) VALUES (42,42);
				INSERT INTO tags (id, tag) VALUES (10,'История');
				INSERT INTO questions (id, tag_id) VALUES (10,10);
				INSERT INTO users_questions (user_id, question_id) VALUES (42,10);
			`); err != nil {
				t.Fatal(err)
			}

			statement := "DROP TABLE learner_tag_audio"
			if tt.rows == 1 {
				statement = "INSERT INTO learner_tag_audio (learner_id, tag_id) VALUES (42,10)"
			}

			if _, err := source.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}

			path := filepath.Join(t.TempDir(), "target.sqlite3")

			counts, err := copyDatabase(ctx, source, path)
			if err != nil || counts["learner_tag_audio"] != tt.rows {
				t.Fatalf("перенос: %v, %v", counts, err)
			}

			dest, err := sqlite.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer dest.Close()

			got, err := sqlite.NewCatalogStore(dest, nil).TagAudio(ctx, 42, 10)
			if err != nil || got != (tt.rows == 1) {
				t.Fatalf("перенесённое состояние: %t, %v", got, err)
			}
		})
	}
}
