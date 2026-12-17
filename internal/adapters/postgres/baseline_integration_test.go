package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aarondl/sqlboiler/v4/boil"
	_ "github.com/lib/pq"
)

func TestBaselinePostgres(t *testing.T) {
	ctx, tx := openBaseline(t)
	baselineCheckIntegrity(t, ctx, tx, [4]int{})

	baselineSQLFile(t, ctx, tx, "testdata/learning_baseline.sql")
	baselineCheckIntegrity(t, ctx, tx, [4]int{})

	baselineStorageWorkload(t, ctx, tx)
}

func openBaseline(t *testing.T) (context.Context, *sql.Tx) {
	t.Helper()

	dsn := os.Getenv("TG_BOT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("укажите TG_BOT_TEST_POSTGRES_DSN для отдельной тестовой базы")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = tx.Rollback() })

	schema := fmt.Sprintf("tg_bot_baseline_%d", time.Now().UnixNano())
	baselineExec(t, ctx, tx, "CREATE SCHEMA "+schema+"; SET LOCAL search_path TO "+schema)

	baselineExec(t, ctx, tx, readBaselineSchema(t))

	return ctx, tx
}

func readBaselineSchema(t *testing.T) string {
	t.Helper()
	return readUpMigration(t, "00005_schema.sql")
}

func readUpMigration(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile("../../../migrations/postgres/" + name)
	if err != nil {
		t.Fatal(err)
	}

	up, _, found := strings.Cut(string(data), "-- +goose Down")
	if !found {
		t.Fatal("в миграции отсутствует секция Goose Down")
	}

	return up
}

func baselineStorageWorkload(t *testing.T, ctx context.Context, tx *sql.Tx) {
	t.Helper()

	legacyDB := boil.GetDB()
	counting := &baselineCounter{Tx: tx}

	boil.SetDB(counting)
	defer boil.SetDB(legacyDB)

	baselineMeasure(t, counting, "запись карточки после разбора CSV", func() error {
		return (legacyQuestion{}).SaveQuestions(ctx, "Что такое указатель?", "Основы Go", []string{"Адрес объекта", "Очередь"}, 21)
	})
	baselineMeasure(t, counting, "подбор готовой карточки", func() error {
		q, err := (legacyReview{}).GetRandomNearestQuestionWithAnswer(ctx, 21)
		if err != nil {
			return err
		}

		if q.QuestionID != 201 {
			return fmt.Errorf("подобран вопрос %d вместо готовой карточки 201", q.QuestionID)
		}

		return nil
	})

	baselineExec(t, ctx, tx, "SAVEPOINT before_tag_delete")

	if err := (legacyTag{}).DeleteQuestionsByTag(ctx, 21, "Основы Go"); err != nil {
		t.Fatal(err)
	}

	var selected, untouched int

	err := tx.QueryRowContext(ctx, `
		SELECT count(*) FILTER (WHERE uq.user_id = 21 AND tg.id = 101),
		       count(*) FILTER (WHERE uq.user_id = 22 AND tg.id = 101 OR uq.user_id = 21 AND tg.id = 102)
		FROM users_questions uq JOIN questions q ON q.id = uq.question_id JOIN tags tg ON tg.id = q.tag_id
		WHERE uq.deleted_at IS NULL
	`).Scan(&selected, &untouched)
	if err != nil || selected != 0 || untouched != 2 {
		t.Fatalf("удаление по тегу оставило %d выбранных и %d посторонних записей: %v", selected, untouched, err)
	}

	baselineExec(t, ctx, tx, "ROLLBACK TO SAVEPOINT before_tag_delete")

	baselineExec(t, ctx, tx, `
		INSERT INTO answers (question_id, answer, is_correct) VALUES (201, 'Лишний ответ', true);
		UPDATE answers SET is_correct = false WHERE question_id = 202;
		INSERT INTO users_questions (question_id, user_id) VALUES (201, 21);
		INSERT INTO tags (tag) VALUES ('Основы Go');
	`)
	baselineCheckIntegrity(t, ctx, tx, [4]int{0, 2, 1, 1})
}

func baselineExec(t *testing.T, ctx context.Context, tx *sql.Tx, statement string) {
	t.Helper()

	if _, err := tx.ExecContext(ctx, statement); err != nil {
		t.Fatal(err)
	}
}

func baselineSQLFile(t *testing.T, ctx context.Context, tx *sql.Tx, path string) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("данные из %s", path)
	baselineExec(t, ctx, tx, string(data))
}

func baselineCheckIntegrity(t *testing.T, ctx context.Context, tx *sql.Tx, want [4]int) {
	t.Helper()

	queries := [4]string{
		`SELECT
			(SELECT count(*) FROM questions q LEFT JOIN tags tg ON tg.id = q.tag_id WHERE tg.id IS NULL)
			+ (SELECT count(*) FROM answers a LEFT JOIN questions q ON q.id = a.question_id WHERE q.id IS NULL)
			+ (SELECT count(*) FROM users_questions uq LEFT JOIN questions q ON q.id = uq.question_id
				LEFT JOIN users u ON u.tg_user_id = uq.user_id WHERE q.id IS NULL OR u.tg_user_id IS NULL)`,
		`SELECT count(*) FROM questions q WHERE q.deleted_at IS NULL AND
			(SELECT count(*) FROM answers a WHERE a.question_id = q.id AND a.is_correct AND a.deleted_at IS NULL) <> 1`,
		`SELECT count(*) FROM (SELECT user_id, question_id FROM users_questions WHERE deleted_at IS NULL
			GROUP BY user_id, question_id HAVING count(*) > 1) duplicates`,
		`SELECT count(*) FROM (SELECT tag FROM tags WHERE deleted_at IS NULL GROUP BY tag HAVING count(*) > 1) duplicates`,
	}

	var got [4]int
	for i, query := range queries {
		if err := tx.QueryRowContext(ctx, query).Scan(&got[i]); err != nil {
			t.Fatal(err)
		}
	}

	if got != want {
		t.Fatalf("нарушенные связи, неверные ответы, дубли прогресса и тегов: %v, ожидалось %v", got, want)
	}

	t.Logf("нарушенные связи, вопросы с неверным числом ответов, дубли прогресса и тегов: %v", got)
}

type baselineCounter struct {
	*sql.Tx
	queries int
}

func (c *baselineCounter) totalQueries() int { return c.queries }

func (c *baselineCounter) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	c.queries++
	return c.Tx.ExecContext(ctx, query, args...)
}

func (c *baselineCounter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	c.queries++
	return c.Tx.QueryContext(ctx, query, args...)
}

func (c *baselineCounter) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	c.queries++
	return c.Tx.QueryRowContext(ctx, query, args...)
}

func baselineMeasure(t *testing.T, db interface{ totalQueries() int }, operation string, run func() error) {
	t.Helper()

	const samples = 30

	durations := make([]time.Duration, samples)
	minQueries, maxQueries := 0, 0

	for i := range durations {
		before := db.totalQueries()
		start := time.Now()

		if err := run(); err != nil {
			t.Fatalf("%s: %v", operation, err)
		}

		durations[i] = time.Since(start)

		count := db.totalQueries() - before
		if i == 0 || count < minQueries {
			minQueries = count
		}

		maxQueries = max(maxQueries, count)
	}

	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[(samples*95+99)/100-1]
	t.Logf("%s: %d–%d запросов на операцию, p95 %v, %d измерений", operation, minQueries, maxQueries, p95, samples)
}
