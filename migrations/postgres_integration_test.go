package migrations_test

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"bot/migrations"

	"github.com/lib/pq"
)

func TestEmbeddedPostgresMigration(t *testing.T) {
	t.Run("fresh and existing version 5", func(t *testing.T) {
		db := openMigrationSchema(t)
		ctx := t.Context()

		if err := migrations.Up(ctx, db); err != nil {
			t.Fatal(err)
		}

		execMigrationSQL(t, db, "INSERT INTO users (tg_user_id, chat_id) VALUES (42, 42)")
		execMigrationSQL(t, db, `
			DROP TRIGGER schedule_study_reminder ON users_questions;
			DROP FUNCTION schedule_study_reminder();
			DROP TABLE study_reminders;
			DROP TABLE learner_tag_audio;
			DROP TABLE mcp_card_keys;
			DROP TABLE mcp_access_tokens;
			DROP TABLE mcp_oauth_grants;
			ALTER TABLE users_questions DROP COLUMN total_shown;
			INSERT INTO tags (id, tag) VALUES (10, 'История');
			INSERT INTO questions (id, tag_id) VALUES (10, 10);
			INSERT INTO users_questions (user_id, question_id, total_correct, total_wrong) VALUES (42, 10, 4, 2);
			DROP TABLE goose_db_version;
			CREATE TABLE schema_migrations (version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL);
			INSERT INTO schema_migrations VALUES (5, false);
		`)

		for range 2 {
			if err := migrations.Up(ctx, db); err != nil {
				t.Fatal(err)
			}
		}

		var version int

		err := db.QueryRowContext(ctx, `
			SELECT max(version_id) FROM goose_db_version WHERE is_applied
		`).Scan(&version)
		if err != nil || version != 11 {
			t.Fatalf("Goose version = %d, want 11 (error: %v)", version, err)
		}

		var id int

		err = db.QueryRowContext(ctx, "SELECT tg_user_id FROM users WHERE tg_user_id = 42").Scan(&id)
		if err != nil || id != 42 {
			t.Fatalf("existing user = %d, want 42 (error: %v)", id, err)
		}
		var shown int
		err = db.QueryRowContext(ctx, "SELECT total_shown FROM users_questions WHERE user_id = 42 AND question_id = 10").Scan(&shown)
		if err != nil || shown != 6 {
			t.Fatalf("historical shows = %d, want 6 (error: %v)", shown, err)
		}

		var audio int

		err = db.QueryRowContext(ctx, "SELECT count(*) FROM learner_tag_audio").Scan(&audio)
		if err != nil || audio != 0 {
			t.Fatalf("audio settings after migration = %d, want 0 (error: %v)", audio, err)
		}

		var days int

		err = db.QueryRowContext(ctx, `SELECT next_on - (now() AT TIME ZONE 'UTC')::date
			FROM study_reminders WHERE learner_id = 42 AND enabled`).Scan(&days)
		if err != nil || days != 2 {
			t.Fatalf("existing learner reminder starts in %d days, want 2 (error: %v)", days, err)
		}
	})

	t.Run("partial or dirty legacy migration", func(t *testing.T) {
		db := openMigrationSchema(t)
		execMigrationSQL(t, db, `
			CREATE TABLE schema_migrations (version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL);
			INSERT INTO schema_migrations VALUES (4, false);
		`)

		err := migrations.Up(t.Context(), db)
		if err == nil || !strings.Contains(err.Error(), "from version 4 to 5") {
			t.Fatalf("expected a legacy version error, got %v", err)
		}

		execMigrationSQL(t, db, "UPDATE schema_migrations SET version = 5, dirty = true")

		err = migrations.Up(t.Context(), db)
		if err == nil || !strings.Contains(err.Error(), "version 5 is dirty") {
			t.Fatalf("expected a dirty version error, got %v", err)
		}
	})
}

func TestMCPKeysMigration(t *testing.T) {
	db := openMigrationSchema(t)

	ctx := t.Context()
	if err := migrations.CheckMCPSchema(ctx, db); err == nil {
		t.Fatal("expected an error before schema creation")
	}

	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}

	if err := migrations.CheckMCPSchema(ctx, db); err != nil {
		t.Fatal(err)
	}

	execMigrationSQL(t, db, `
		INSERT INTO users (tg_user_id, chat_id) VALUES (42, 42), (43, 43);
		INSERT INTO tags (id, tag) VALUES (10, 'MCP');
		INSERT INTO questions (id, tag_id) VALUES (10, 10), (11, 10);
		INSERT INTO mcp_card_keys VALUES
			(42, '95ff18b4-881f-45a9-9f33-e552210f480b', 10),
			(43, '95ff18b4-881f-45a9-9f33-e552210f480b', 10);
		UPDATE questions SET deleted_at = now() WHERE id = 10;
	`)

	for _, tt := range []struct {
		name string
		id   int
		key  string
		card int
		code pq.ErrorCode
	}{
		{"duplicate key after soft delete", 42, "95ff18b4-881f-45a9-9f33-e552210f480b", 11, "23505"},
		{"second key for card", 42, "cf57da81-086d-4c96-b009-0c7fb30ca110", 10, "23505"},
		{"unknown learner", 99, "cf57da81-086d-4c96-b009-0c7fb30ca110", 10, "23503"},
		{"unknown card", 42, "cf57da81-086d-4c96-b009-0c7fb30ca110", 99, "23503"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := db.ExecContext(t.Context(), "INSERT INTO mcp_card_keys VALUES ($1, $2, $3)", tt.id, tt.key, tt.card)

			var pgErr *pq.Error
			if !errors.As(err, &pgErr) || pgErr.Code != tt.code {
				t.Fatalf("error = %v, want PostgreSQL code %s", err, tt.code)
			}
		})
	}
}

func openMigrationSchema(t *testing.T) *sql.DB {
	t.Helper()

	dsn := os.Getenv("TG_BOT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TG_BOT_TEST_POSTGRES_DSN to an isolated PostgreSQL test database")
	}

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

	schema := fmt.Sprintf("tg_bot_migration_%d", time.Now().UnixNano())
	quotedSchema := pq.QuoteIdentifier(schema)
	execMigrationSQL(t, admin, "CREATE SCHEMA "+quotedSchema)
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + quotedSchema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})

	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	return db
}

func execMigrationSQL(t *testing.T, db *sql.DB, statement string) {
	t.Helper()

	if _, err := db.ExecContext(t.Context(), statement); err != nil {
		t.Fatal(err)
	}
}
