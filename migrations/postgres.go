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
