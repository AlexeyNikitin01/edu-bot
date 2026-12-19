package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"bot/internal/domain/learner"
	"bot/internal/ports"
	"github.com/lib/pq"
)

type pgCriteria struct {
	id       int64
	extra    []any
	narrowed bool
}

type pgCRUD[E, C, O any] struct {
	db        transactions
	table     string
	selectSQL string
	lockAlias string
	criteria  func(C) pgCriteria
	identity  func(E) int64
	insert    func(context.Context, *sql.Tx, learner.ID, int64, E, O) (E, error)
	replace   func(context.Context, *sql.Tx, learner.ID, E, E, O, bool) (E, error)
	remove    func(context.Context, *sql.Tx, learner.ID, E) error
	scan      func(*sql.Rows) (E, error)
	expand    func(context.Context, *sql.Tx, E) (E, error)
	group     func(E) int64
	needsLock func(O) bool
	listLimit func(O) int
	validate  func(context.Context, *sql.Tx, learner.ID, E) error
}

type pgOperation uint8

const (
	pgCreate pgOperation = iota
	pgUpdate
	pgPut
	pgReplace
	pgDelete
)

func (s pgCRUD[E, C, O]) ReserveID(ctx context.Context) (int64, error) {
	var id int64

	err := s.run(ctx, nil, func(tx *sql.Tx) error {
		var err error

		id, err = allocateCRUDID(ctx, tx, s.table)

		return err
	}, false)
	if err != nil {
		return 0, err
	}

	return id, nil
}

func (s pgCRUD[E, C, O]) Get(ctx context.Context, f ports.Filter[C], o ports.Opts[O]) (E, error) {
	var value E

	err := s.run(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}, func(tx *sql.Tx) error {
		var err error

		value, err = s.find(ctx, tx, f, false, true)

		return err
	}, o.Repository.LockForUpdate)
	if err != nil {
		var zero E
		return zero, err
	}

	return value, nil
}

func (s pgCRUD[E, C, O]) All(ctx context.Context, f ports.Filter[C], o ports.Opts[O]) ([]E, error) {
	result := make([]E, 0)

	err := s.run(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}, func(tx *sql.Tx) error {
		suffix := " ORDER BY e." + s.keyColumn()
		if s.listLimit != nil {
			if limit := s.listLimit(o.Entity); limit > 0 {
				suffix += fmt.Sprintf(" LIMIT %d", limit)
			}
		}

		rows, err := s.query(ctx, tx, f, suffix)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			value, err := s.scan(rows)
			if err != nil {
				return err
			}

			result = append(result, value)
		}

		if err = rows.Err(); err != nil {
			return err
		}

		for i, value := range result {
			result[i], err = s.enrich(ctx, tx, value)
			if err != nil {
				return err
			}
		}

		return nil
	}, o.Repository.LockForUpdate)
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (s pgCRUD[E, C, O]) Create(ctx context.Context, f ports.Filter[C], e E, o ports.Opts[O]) (E, error) {
	return s.one(ctx, pgCreate, f, e, o)
}
func (s pgCRUD[E, C, O]) Update(ctx context.Context, f ports.Filter[C], e E, o ports.Opts[O]) (E, error) {
	return s.one(ctx, pgUpdate, f, e, o)
}
func (s pgCRUD[E, C, O]) Put(ctx context.Context, f ports.Filter[C], e E, o ports.Opts[O]) (E, error) {
	return s.one(ctx, pgPut, f, e, o)
}
func (s pgCRUD[E, C, O]) Delete(ctx context.Context, f ports.Filter[C], e E, o ports.Opts[O]) error {
	_, err := s.one(ctx, pgDelete, f, e, o)

	return err
}

func (s pgCRUD[E, C, O]) one(ctx context.Context, op pgOperation, f ports.Filter[C], e E, o ports.Opts[O]) (E, error) {
	result, err := s.batch(ctx, op, []ports.CRUDItem[E, C, O]{{Filter: f, Entity: e, Opts: o}})
	if err != nil {
		var zero E
		return zero, singleCRUDError(err)
	}

	return result[0], nil
}

func (s pgCRUD[E, C, O]) UpdateMany(ctx context.Context, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	return s.batch(ctx, pgUpdate, items)
}
func (s pgCRUD[E, C, O]) PutMany(ctx context.Context, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	return s.batch(ctx, pgPut, items)
}

type pgTarget struct {
	index int
	id    int64
	group int64
}

func (s pgCRUD[E, C, O]) batch(ctx context.Context, op pgOperation, items []ports.CRUDItem[E, C, O]) ([]E, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	result := make([]E, len(items))
	if len(items) == 0 {
		return result, nil
	}

	err := s.run(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted}, func(tx *sql.Tx) error {
		targets, err := s.targets(ctx, tx, op, items)
		if err != nil {
			return err
		}

		for _, target := range targets {
			item := items[target.index]

			result[target.index], err = s.mutate(ctx, tx, op, item, target.id, len(items) > 1)
			if err != nil {
				return &ports.CRUDItemError{Index: target.index, Err: err}
			}
		}

		if s.validate != nil {
			for i, value := range result {
				if err = s.validate(ctx, tx, items[i].Filter.Scope.LearnerID, value); err != nil {
					return &ports.CRUDItemError{Index: i, Err: err}
				}
			}
		}

		return nil
	}, false)
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (s pgCRUD[E, C, O]) targets(ctx context.Context, tx *sql.Tx, op pgOperation, items []ports.CRUDItem[E, C, O]) ([]pgTarget, error) {
	targets := make([]pgTarget, 0, len(items))

	seen := make(map[int64]struct{}, len(items))
	for i, item := range items {
		target, err := s.target(ctx, tx, op, i, item)
		if err != nil {
			return nil, &ports.CRUDItemError{Index: i, Err: err}
		}

		if _, ok := seen[target.id]; ok {
			return nil, &ports.CRUDItemError{Index: i, Err: ports.ErrCRUDConflict}
		}

		seen[target.id] = struct{}{}
		targets = append(targets, target)
	}

	slices.SortFunc(targets, func(a, b pgTarget) int {
		if a.group < b.group || a.group == b.group && a.id < b.id {
			return -1
		}

		if a == b {
			return 0
		}

		return 1
	})

	return targets, nil
}

func (s pgCRUD[E, C, O]) target(ctx context.Context, tx *sql.Tx, op pgOperation, i int, item ports.CRUDItem[E, C, O]) (pgTarget, error) {
	key := s.criteria(item.Filter.Criteria)

	target := pgTarget{index: i, id: key.id}
	if item.Filter.Scope.LearnerID <= 0 || key.id < 0 {
		return target, ports.ErrCRUDInvalid
	}

	if item.Opts.Repository.LockForUpdate && op != pgUpdate {
		return target, ports.ErrCRUDUnsupportedOption
	}

	if op == pgPut && key.id <= 0 {
		return target, ports.ErrCRUDInvalid
	}

	if op == pgCreate {
		return target, nil
	}

	if !key.narrowed {
		return target, ports.ErrCRUDInvalid
	}

	value, err := s.find(ctx, tx, item.Filter, false, false)
	if op == pgPut && errors.Is(err, ports.ErrCRUDNotFound) {
		if s.group != nil {
			target.group = s.group(item.Entity)
		}

		return target, nil
	}

	if err != nil {
		return target, err
	}

	target.id = s.identity(value)
	if s.group != nil {
		target.group = s.group(value)
	}

	return target, nil
}

func (s pgCRUD[E, C, O]) mutate(ctx context.Context, tx *sql.Tx, op pgOperation, item ports.CRUDItem[E, C, O], id int64, batch bool) (E, error) {
	var zero E

	f, e := item.Filter, item.Entity

	requested := s.identity(e)
	if requested < 0 || id != 0 && requested != 0 && requested != id {
		return zero, ports.ErrCRUDInvalid
	}

	if op == pgCreate {
		if s.table != "users" && requested != 0 && id == 0 {
			return zero, ports.ErrCRUDInvalid
		}

		return s.create(ctx, tx, item, id)
	}

	if op == pgPut {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, $2))", "crud:"+s.table, id); err != nil {
			return zero, err
		}
	}

	lock := batch || op != pgUpdate || item.Opts.Repository.LockForUpdate || s.needsLock == nil || s.needsLock(item.Opts.Entity)

	current, err := s.find(ctx, tx, f, lock, true)
	if op == pgPut && errors.Is(err, ports.ErrCRUDNotFound) {
		value, err := s.create(ctx, tx, item, id)

		var pgErr *pq.Error

		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.Constraint == s.table+"_pkey" {
			return zero, ports.ErrCRUDNotFound
		}

		return value, err
	}

	if err != nil {
		return zero, err
	}

	if s.identity(current) != id {
		return zero, ports.ErrCRUDConflict
	}

	if op == pgDelete {
		return current, s.remove(ctx, tx, f.Scope.LearnerID, current)
	}

	return s.replace(ctx, tx, f.Scope.LearnerID, current, e, item.Opts.Entity, op == pgPut || op == pgReplace)
}

func singleCRUDError(err error) error {
	if item, ok := err.(*ports.CRUDItemError); ok {
		return fmt.Errorf("элемент %d: %w", item.Index, item.Err)
	}

	return err
}

func (s pgCRUD[E, C, O]) create(ctx context.Context, tx *sql.Tx, item ports.CRUDItem[E, C, O], id int64) (E, error) {
	var zero E

	if s.table != "users" {
		if id == 0 {
			var err error

			id, err = allocateCRUDID(ctx, tx, s.table)
			if err != nil {
				return zero, err
			}
		} else {
			var allocated bool

			err := tx.QueryRowContext(ctx, "SELECT COALESCE(pg_sequence_last_value(pg_get_serial_sequence($1, 'id')::regclass),0) >= $2::bigint", s.table, id).Scan(&allocated)
			if err != nil {
				return zero, err
			}

			if !allocated {
				return zero, ports.ErrCRUDInvalid
			}
		}
	}

	entity, err := s.insert(ctx, tx, item.Filter.Scope.LearnerID, id, item.Entity, item.Opts.Entity)
	if err != nil {
		return zero, err
	}

	key := s.criteria(item.Filter.Criteria)
	args := append([]any{item.Filter.Scope.LearnerID, key.id}, key.extra...)
	args = append(args, s.identity(entity))

	rows, err := tx.QueryContext(ctx, s.selectSQL+fmt.Sprintf(" AND e.%s=$%d", s.keyColumn(), len(args)), args...)
	if err != nil {
		return zero, err
	}

	if _, err = readCRUDOne(rows, s.scan); err != nil {
		return zero, err
	}

	return entity, nil
}

func (s pgCRUD[E, C, O]) keyColumn() string {
	if s.table == "users" {
		return "tg_user_id"
	}

	return "id"
}

func (s pgCRUD[E, C, O]) query(ctx context.Context, tx *sql.Tx, f ports.Filter[C], suffix string) (*sql.Rows, error) {
	key := s.criteria(f.Criteria)
	if f.Scope.LearnerID <= 0 || key.id < 0 {
		return nil, ports.ErrCRUDInvalid
	}

	args := append([]any{f.Scope.LearnerID, key.id}, key.extra...)

	return tx.QueryContext(ctx, s.selectSQL+suffix, args...)
}

func (s pgCRUD[E, C, O]) find(ctx context.Context, tx *sql.Tx, f ports.Filter[C], lock, expand bool) (E, error) {
	var zero E

	suffix := " LIMIT 2"
	if lock {
		suffix += " FOR UPDATE OF " + s.lockAlias
	}

	rows, err := s.query(ctx, tx, f, suffix)
	if err != nil {
		return zero, err
	}

	value, err := readCRUDOne(rows, s.scan)
	if err != nil || !expand {
		return value, err
	}

	return s.enrich(ctx, tx, value)
}

func (s pgCRUD[E, C, O]) enrich(ctx context.Context, tx *sql.Tx, value E) (E, error) {
	if s.expand != nil {
		return s.expand(ctx, tx, value)
	}

	return value, nil
}

func (s pgCRUD[E, C, O]) run(ctx context.Context, options *sql.TxOptions, run func(*sql.Tx) error, unsupported bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if unsupported {
		return ports.ErrCRUDUnsupportedOption
	}

	err := withCRUDTransaction(ctx, s.db, options, run)
	if err == nil {
		return nil
	}

	if ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}

	var pgErr *pq.Error
	if errors.As(err, &pgErr) && strings.HasPrefix(string(pgErr.Code), "23") {
		return errors.Join(ports.ErrCRUDConflict, err)
	}

	return err
}
