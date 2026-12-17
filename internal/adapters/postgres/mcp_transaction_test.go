package postgres_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"

	"github.com/lib/pq"
)

func TestMCPTransactionOutcome(t *testing.T) {
	ctx, _, conn, schema, exec := openCommitted(t)
	seedCRUD(exec)
	execMCPKeys(t, exec)
	exec("ALTER TABLE questions ADD CONSTRAINT unique_question_text UNIQUE (question) DEFERRABLE INITIALLY DEFERRED")
	exec("ALTER TABLE questions ADD CONSTRAINT allowed_question_text CHECK (question <> 'reject before commit')")

	connector, err := pq.NewConnector(os.Getenv("TG_BOT_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}

	fault := &commitFault{}

	db := sql.OpenDB(mcpFaultConnector{Connector: connector, fault: fault})
	defer db.Close()

	db.SetMaxIdleConns(0)

	reader := catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Card)
	scope := ports.CRUDScope{LearnerID: 21}

	for _, tt := range []struct {
		name, key, text string
		effect          int32
		want            error
	}{
		{"statement failure", firstMCPKey, "reject before commit", noCommitFault, ports.ErrCRUDConflict},
		{"deferred constraint failure", secondMCPKey, "duplicate at commit", noCommitFault, ports.ErrCRUDConflict},
		{"cancelled before commit", thirdMCPKey, "cancel before commit", cancelBeforeCommit, context.Canceled},
		{"lost commit acknowledgement", fourthMCPKey, "committed without acknowledgement", loseCommitAck, ports.ErrSaveUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writer, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()

			if _, err := writer.ExecContext(ctx, "SELECT set_config('search_path', $1, false)", schema); err != nil {
				t.Fatal(err)
			}

			service := catalog.NewMCPCardService(postgres.NewQuestionCRUD(writer), question.Card)

			if tt.name == "deferred constraint failure" {
				exec("UPDATE questions SET question='duplicate at commit' WHERE id=1")
			}

			writeCtx, cancel := context.WithCancel(ctx)
			defer cancel()

			fault.cancel = cancel
			fault.mode.Store(tt.effect)

			_, err = service.Put(writeCtx, scope, mcpPut(0, tt.key, tt.text))
			if !errors.Is(err, tt.want) || errors.Is(err, ports.ErrSaveUnknown) != (tt.want == ports.ErrSaveUnknown) {
				t.Fatalf("put returned %v, want %v", err, tt.want)
			}

			card, err := reader.Get(ctx, scope, ports.QuestionCriteria{ClientKey: tt.key})
			if tt.want != ports.ErrSaveUnknown {
				if !errors.Is(err, ports.ErrCRUDNotFound) {
					t.Fatalf("rolled-back UUID returned %+v, %v", card, err)
				}

				return
			}

			if err != nil || card.Text != tt.text {
				t.Fatalf("verification by UUID returned %+v, %v", card, err)
			}

			saved, err := reader.Get(ctx, scope, ports.QuestionCriteria{ID: card.ID})
			if err != nil || saved.Text != card.Text || len(saved.Answers) != 1 {
				t.Fatalf("verification by ID returned %+v, %v", saved, err)
			}
		})
	}
}

const (
	noCommitFault int32 = iota
	cancelBeforeCommit
	loseCommitAck
)

type commitFault struct {
	mode   atomic.Int32
	cancel context.CancelFunc
}

type mcpFaultConnector struct {
	driver.Connector
	fault *commitFault
}

func (c mcpFaultConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}

	return mcpFaultConn{Conn: conn, fault: c.fault}, nil
}

type mcpFaultConn struct {
	driver.Conn
	fault *commitFault
}

func (c mcpFaultConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}

	return mcpFaultTx{Tx: tx, fault: c.fault}, nil
}

func (c mcpFaultConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	result, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
	if err == nil && c.fault.mode.Load() == cancelBeforeCommit && query == "INSERT INTO mcp_card_keys (learner_id,client_key,question_id) VALUES ($1,$2::uuid,$3)" {
		c.fault.cancel()
	}

	return result, err
}

func (c mcpFaultConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

type mcpFaultTx struct {
	driver.Tx
	fault *commitFault
}

func (tx mcpFaultTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}

	if tx.fault.mode.Load() == loseCommitAck {
		return io.ErrUnexpectedEOF
	}

	return nil
}
