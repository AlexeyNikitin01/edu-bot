package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"bot/internal/ports"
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

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ports.ErrSaveUnknown, err)
	}

	return nil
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
