package migrations_test

import (
	"database/sql"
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
		if err != nil || version != 5 {
			t.Fatalf("Goose version = %d, want 5 (error: %v)", version, err)
		}

		var id int

		err = db.QueryRowContext(ctx, "SELECT tg_user_id FROM users WHERE tg_user_id = 42").Scan(&id)
		if err != nil || id != 42 {
			t.Fatalf("existing user = %d, want 42 (error: %v)", id, err)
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
