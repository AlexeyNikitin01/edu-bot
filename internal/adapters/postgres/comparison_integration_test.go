package postgres_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"bot/internal/adapters/postgres"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"github.com/aarondl/sqlboiler/v4/boil"
)

type queryCount struct{ value atomic.Int64 }

func (c *queryCount) totalQueries() int { return int(c.value.Load()) }

type countedConnector struct {
	driver.Connector
	counter *queryCount
}

func (c countedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil || c.counter == nil {
		return conn, err
	}

	return countedConn{Conn: conn, counter: c.counter}, nil
}

type countedConn struct {
	driver.Conn
	counter *queryCount
}

func (c countedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}
func (c countedConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.counter.value.Add(1)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}
func (c countedConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.counter.value.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func TestCompareStoragePaths(t *testing.T) {
	counter := &queryCount{}
	ctx, _, conn, _, exec := openCommittedCounted(t, counter)

	fixture, err := os.ReadFile("testdata/learning_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}

	exec(string(fixture))

	legacyDB := boil.GetDB()
	defer boil.SetDB(legacyDB)

	baselineTx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer baselineTx.Rollback()

	boil.SetDB(baselineTx)

	const (
		text    = "Сравнение путей"
		tagName = "Основы Go"
	)

	answers := []string{"Правильный ответ", "Другой ответ"}

	baselineMeasure(t, counter, "исходная запись карточки", func() error {
		return (legacyQuestion{}).SaveQuestions(ctx, text, tagName, answers, 21)
	})
	baselineMeasure(t, counter, "исходный подбор карточки", func() error {
		_, err := (legacyReview{}).GetRandomNearestQuestionWithAnswer(ctx, 21)
		return err
	})

	if err = baselineTx.Rollback(); err != nil {
		t.Fatal(err)
	}

	writer := postgres.NewQuestionWriter(conn, nil)
	reader := postgres.NewReviewStore(conn, nil)

	baselineMeasure(t, counter, "новая запись карточки", func() error {
		return writer.Create(ctx, tagName, func(tagID int64) (question.State, progress.State, error) {
			q, err := question.NewAggregate(tagID, text, answers)
			if err != nil {
				return question.State{}, progress.State{}, err
			}

			state, err := progress.Initial(21, time.Now())

			return q.State(), state, err
		})
	})
	baselineMeasure(t, counter, "новый подбор карточки", func() error {
		_, err := reader.DueCard(ctx, 21, time.Now(), 0)
		return err
	})

	closeLegacyRead(t, ctx, conn, exec, text)
}

func closeLegacyRead(t *testing.T, ctx context.Context, conn *sql.Conn, exec func(string), text string) {
	t.Helper()
	exec(`UPDATE users_questions SET time_repeat=now()+INTERVAL '1 hour' WHERE user_id=21;
		UPDATE users_questions SET time_repeat=now()-INTERVAL '1 hour' WHERE id=(
		SELECT max(id) FROM users_questions WHERE user_id=21)`)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	boil.SetDB(tx)

	got, err := (legacyReview{}).GetRandomNearestQuestionWithAnswer(ctx, 21)
	if err != nil {
		t.Fatal(err)
	}

	if got.R.GetQuestion().Question != text {
		t.Fatal("исходный маршрут не прочитал карточку, записанную новой версией")
	}
}
