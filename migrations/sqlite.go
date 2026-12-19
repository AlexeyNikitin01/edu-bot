package migrations

import (
	"context"
	"database/sql"
	"embed"
	"io/fs"

	"github.com/pressly/goose/v3"
)

//go:embed sqlite/*.sql
var sqliteMigrations embed.FS

func UpSQLite(ctx context.Context, db *sql.DB) error {
	source, err := fs.Sub(sqliteMigrations, "sqlite")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, source)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}
