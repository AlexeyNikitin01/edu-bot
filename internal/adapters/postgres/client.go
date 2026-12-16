package postgres

import (
	"context"
	"database/sql"
	"strings"

	"bot/internal/config"
	_ "github.com/lib/pq"
)

func Connect(ctx context.Context, cfg *config.PG) (*sql.DB, error) {
	value := strings.NewReplacer("\\", "\\\\", "'", "\\'")
	fields := []string{"host", "port", "user", "dbname", "password", "sslmode"}
	values := []string{cfg.Host, cfg.Port, cfg.User, cfg.DBName, cfg.Password, cfg.SSLmode}

	var dsn strings.Builder

	for i, field := range fields {
		if values[i] == "" && field != "password" {
			continue
		}

		dsn.WriteString(field + "='" + value.Replace(values[i]) + "' ")
	}

	return ConnectDSN(ctx, dsn.String())
}

func ConnectDSN(ctx context.Context, dsn string) (*sql.DB, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}

	if err = db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}
