package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"bot/internal/ports"

	"github.com/lib/pq"
)

func withCRUDTransaction(ctx context.Context, db transactions, options *sql.TxOptions, run func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, options)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err = run(tx); err != nil {
		return err
	}

	if err = ctx.Err(); err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		if options != nil && options.ReadOnly || commitRejected(err) {
			return err
		}

		if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
			return ctx.Err()
		}

		return fmt.Errorf("%w: %w", ports.ErrSaveUnknown, err)
	}

	return nil
}

func commitRejected(err error) bool {
	if errors.Is(err, pq.ErrInFailedTransaction) {
		return true
	}

	var pgErr *pq.Error
	if !errors.As(err, &pgErr) {
		return false
	}

	return pgErr.Code.Class() == "23" || pgErr.Code == "40001" || pgErr.Code == "40P01"
}

func readCRUDOne[E any](rows *sql.Rows, scan func(*sql.Rows) (E, error)) (E, error) {
	defer rows.Close()

	var zero E

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return zero, err
		}

		return zero, ports.ErrCRUDNotFound
	}

	entity, err := scan(rows)
	if err != nil {
		return zero, err
	}

	if rows.Next() {
		return zero, ports.ErrCRUDAmbiguous
	}

	if err = rows.Err(); err != nil {
		return zero, err
	}

	return entity, nil
}

func allocateCRUDID(ctx context.Context, tx *sql.Tx, relation string) (int64, error) {
	var id int64

	err := tx.QueryRowContext(ctx, "SELECT nextval(pg_get_serial_sequence($1, 'id'))", relation).Scan(&id)

	return id, err
}
