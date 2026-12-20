package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed postgres/*.sql
var postgresSQL embed.FS

// Up applies the PostgreSQL migrations embedded in the binary.
func Up(ctx context.Context, db *sql.DB) error {
	source, err := fs.Sub(postgresSQL, "postgres")
	if err != nil {
		return fmt.Errorf("open embedded PostgreSQL migrations: %w", err)
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL migration lock: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, source, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL migration provider: %w", err)
	}

	_, err = provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply PostgreSQL migrations: %w", err)
	}

	return nil
}

func CheckMCPSchema(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT learner_id, client_key, question_id FROM mcp_card_keys LIMIT 0")
	if err != nil {
		return err
	}

	return rows.Close()
}

func CheckMCPTokenSchema(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT learner_id, token_digest, expires_at FROM mcp_access_tokens LIMIT 0")
	if err != nil {
		return err
	}

	return rows.Close()
}

func CheckMCPOAuthSchema(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT flow_digest, access_digest, refresh_digest FROM mcp_oauth_grants LIMIT 0")
	if err != nil {
		return err
	}

	return rows.Close()
}
