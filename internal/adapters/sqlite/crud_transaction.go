package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"bot/internal/ports"

	driver "modernc.org/sqlite"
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

func errorCode(err error) int {
	var sqliteErr *driver.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code()
	}
	return 0
}

func commitRejected(err error) bool {
	code := errorCode(err) & 0xff
	return code == 19 || code == 5 || code == 6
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

	if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq)
        SELECT ?1, 0 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name=?1)`, relation); err != nil {
		return 0, err
	}
	err := tx.QueryRowContext(ctx, "UPDATE sqlite_sequence SET seq=seq+1 WHERE name=?1 RETURNING seq", relation).Scan(&id)

	return id, err
}
