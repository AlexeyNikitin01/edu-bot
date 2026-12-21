package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"bot/internal/adapters/postgres"
	"bot/internal/adapters/sqlite"
	"bot/internal/config"
)

type table struct {
	name     string
	columns  string
	optional bool
}

var tables = []table{
	{"users", "tg_user_id,chat_id,first_name,created_at,updated_at,deleted_at,block", false},
	{"tags", "id,tag,created_at,updated_at,deleted_at,is_pause", false},
	{"learner_tag_audio", "learner_id,tag_id", true},
	{"questions", "id,question,created_at,updated_at,deleted_at,tag_id,is_task", false},
	{"answers", "id,question_id,answer,is_correct,created_at,updated_at,deleted_at", false},
	{"users_questions", "id,question_id,user_id,total_correct,total_wrong,is_edu,poll_id,time_repeat,total_serial,correct_answer,is_pause,created_at,updated_at,deleted_at,total_shown", false},
	{"mcp_card_keys", "learner_id,client_key,question_id", true},
	{"mcp_access_tokens", "learner_id,token_digest,expires_at", true},
	{"mcp_oauth_grants", "flow_digest,browser_digest,approval_digest,code_digest,access_digest,refresh_digest,learner_id,client_id,resource,redirect_uri,state,pkce_challenge,expires_at,access_expires_at", true},
	{"study_reminders", "learner_id,enabled,retry_count,previous_days,interval_days,next_on,lease_until", true},
}

func main() {
	target := flag.String("sqlite", "", "path to a new SQLite database")
	fromConfig := flag.Bool("from-config", false, "read the PostgreSQL settings from the bot configuration")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := migrate(ctx, *fromConfig, *target); err != nil {
		log.Fatal(err)
	}
}

func migrate(ctx context.Context, fromConfig bool, target string) error {
	var legacy *config.PG
	if fromConfig {
		cfg, err := config.NewCfg()
		if err != nil {
			return fmt.Errorf("прочитать конфигурацию: %w", err)
		}
		if cfg.PSQL == nil {
			return errors.New("в конфигурации отсутствует раздел psql")
		}
		legacy = cfg.PSQL
		if target == "" {
			target = cfg.SQLite.Path
		}
	}
	if target == "" {
		target = config.SQLitePath("")
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("файл назначения уже существует: %s", target)
	}

	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var source *sql.DB
	var err error
	if legacy != nil {
		source, err = postgres.Connect(connectCtx, legacy)
	} else {
		dsn := os.Getenv("SOURCE_POSTGRES_DSN")
		if strings.TrimSpace(dsn) == "" {
			return errors.New("укажите SOURCE_POSTGRES_DSN или используйте -from-config")
		}
		source, err = postgres.ConnectDSN(connectCtx, dsn)
	}
	if err != nil {
		return errors.New("не удалось подключиться к исходной PostgreSQL. Проверьте адрес, доступность базы и учётные данные")
	}
	defer source.Close()

	directory := filepath.Dir(target)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(directory, ".sqlite-import-*")
	if err != nil {
		return err
	}
	temporary := temp.Name()
	defer os.Remove(temporary)
	defer os.Remove(temporary + "-wal")
	defer os.Remove(temporary + "-shm")
	if err := temp.Close(); err != nil {
		return err
	}

	counts, err := copyDatabase(ctx, source, temporary)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Link publishes the completed file without overwriting an existing database.
	if err := os.Link(temporary, target); err != nil {
		return fmt.Errorf("сохранить базу SQLite: %w", err)
	}
	for _, relation := range tables {
		if count, ok := counts[relation.name]; ok {
			log.Printf("%s: %d", relation.name, count)
		}
	}
	log.Printf("База SQLite сохранена в %s", target)
	return nil
}

func copyDatabase(ctx context.Context, source *sql.DB, path string) (map[string]int, error) {
	origin, err := source.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer origin.Rollback()

	db, err := sqlite.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	destination, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer destination.Rollback()

	counts := make(map[string]int, len(tables))
	for _, relation := range tables {
		exists := true
		if relation.optional {
			err := origin.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", relation.name).Scan(&exists)
			if err != nil {
				return nil, err
			}
		}
		if !exists {
			continue
		}
		count, err := copyTable(ctx, origin, destination, relation)
		if err != nil {
			return nil, fmt.Errorf("перенести таблицу %s: %w", relation.name, err)
		}
		counts[relation.name] = count
	}

	for _, relation := range []string{"tags", "questions", "answers", "users_questions"} {
		if err := copySequence(ctx, origin, destination, relation); err != nil {
			return nil, fmt.Errorf("перенести последовательность %s: %w", relation, err)
		}
	}

	if err := destination.Commit(); err != nil {
		return nil, err
	}
	var busy, frames, checkpointed int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed); err != nil {
		return nil, err
	}
	if busy != 0 {
		return nil, errors.New("не удалось зафиксировать все страницы SQLite")
	}
	return counts, db.Close()
}

func copySequence(ctx context.Context, origin, destination *sql.Tx, relation string) error {
	var value int64
	if err := origin.QueryRowContext(ctx,
		"SELECT coalesce(pg_sequence_last_value(pg_get_serial_sequence($1, 'id')::regclass),0)", relation,
	).Scan(&value); err != nil {
		return err
	}
	if _, err := destination.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq)
		SELECT ?1, 0 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name=?1)`, relation); err != nil {
		return err
	}
	_, err := destination.ExecContext(ctx, "UPDATE sqlite_sequence SET seq=max(seq,?2) WHERE name=?1", relation, value)
	return err
}

func copyTable(ctx context.Context, origin, destination *sql.Tx, relation table) (int, error) {
	sourceColumns := relation.columns
	switch relation.name {
	case "users_questions":
		var hasShown bool
		if err := origin.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM pg_attribute WHERE attrelid='users_questions'::regclass
			AND attname='total_shown' AND NOT attisdropped)`).Scan(&hasShown); err != nil {
			return 0, err
		}
		if !hasShown {
			sourceColumns = strings.ReplaceAll(sourceColumns, "total_shown", "total_correct+total_wrong")
		}
	case "mcp_card_keys":
		sourceColumns = strings.ReplaceAll(sourceColumns, "client_key", "client_key::text")
	case "study_reminders":
		if _, err := destination.ExecContext(ctx, "DELETE FROM study_reminders"); err != nil {
			return 0, err
		}
		sourceColumns = strings.ReplaceAll(sourceColumns, "next_on", "to_char(next_on,'YYYY-MM-DD')")
	}

	rows, err := origin.QueryContext(ctx, "SELECT "+sourceColumns+" FROM "+relation.name)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	size := strings.Count(relation.columns, ",") + 1
	placeholders := strings.TrimSuffix(strings.Repeat("?,", size), ",")
	insert, err := destination.PrepareContext(ctx, "INSERT INTO "+relation.name+"("+relation.columns+") VALUES ("+placeholders+")")
	if err != nil {
		return 0, err
	}
	defer insert.Close()

	values, pointers := make([]any, size), make([]any, size)
	for i := range values {
		pointers[i] = &values[i]
	}
	count := 0
	for rows.Next() {
		if err := rows.Scan(pointers...); err != nil {
			return 0, err
		}
		for i, value := range values {
			if date, ok := value.(time.Time); ok {
				values[i] = date.UTC()
			}
		}
		if _, err := insert.ExecContext(ctx, values...); err != nil {
			return 0, err
		}
		count++
	}
	return count, rows.Err()
}
