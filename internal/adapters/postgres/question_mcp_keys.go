package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"

	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

type questionItem = ports.CRUDItem[question.State, ports.QuestionCriteria, ports.QuestionOpts]
type questionFilter = ports.Filter[ports.QuestionCriteria]
type questionOptions = ports.Opts[ports.QuestionOpts]

type questionCRUD struct {
	pgCRUD[question.State, ports.QuestionCriteria, ports.QuestionOpts]
}

var questionClientKey = regexp.MustCompile(ports.QuestionClientKeyPattern)

func (s questionCRUD) Get(ctx context.Context, filter questionFilter, opts questionOptions) (question.State, error) {
	key := filter.Criteria.ClientKey
	if key == "" {
		return s.pgCRUD.Get(ctx, filter, opts)
	}

	if filter.Scope.LearnerID <= 0 || filter.Criteria.ID != 0 || !questionClientKey.MatchString(key) {
		return question.State{}, ports.ErrCRUDInvalid
	}

	var card question.State

	err := s.run(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}, func(tx *sql.Tx) error {
		id, err := findQuestionKey(ctx, tx, filter.Scope.LearnerID, key)
		if err != nil {
			return err
		}

		filter.Criteria.ID = id
		card, err = s.find(ctx, tx, filter, false, true)

		return err
	}, opts.Repository.LockForUpdate)
	if err != nil {
		return question.State{}, err
	}

	return card, nil
}

func (s questionCRUD) Put(ctx context.Context, filter questionFilter, entity question.State, opts questionOptions) (question.State, error) {
	if filter.Criteria.Kind == 0 && filter.Criteria.ClientKey == "" {
		return s.pgCRUD.Put(ctx, filter, entity, opts)
	}

	cards, err := s.putCards(ctx, []questionItem{{Filter: filter, Entity: entity, Opts: opts}})
	if err != nil {
		return question.State{}, singleCRUDError(err)
	}

	return cards[0], nil
}

func (s questionCRUD) PutMany(ctx context.Context, items []questionItem) ([]question.State, error) {
	for _, item := range items {
		if item.Filter.Criteria.Kind != 0 || item.Filter.Criteria.ClientKey != "" {
			return s.putCards(ctx, items)
		}
	}

	return s.pgCRUD.PutMany(ctx, items)
}

type scopedQuestionKey struct {
	owner learner.ID
	value string
}

type questionPutTarget struct {
	index  int
	id     int64
	newKey bool
}

func (s questionCRUD) putCards(ctx context.Context, items []questionItem) ([]question.State, error) {
	result := make([]question.State, len(items))

	err := s.run(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted}, func(tx *sql.Tx) error {
		targets, err := s.resolveQuestionPuts(ctx, tx, items)
		if err != nil {
			return err
		}

		for _, target := range targets {
			i := target.index

			result[i], err = s.writeQuestionPut(ctx, tx, items[i], target)
			if err != nil {
				return &ports.CRUDItemError{Index: i, Err: err}
			}
		}

		return nil
	}, false)
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (s questionCRUD) resolveQuestionPuts(ctx context.Context, tx *sql.Tx, items []questionItem) ([]questionPutTarget, error) {
	targets := make([]questionPutTarget, len(items))
	keys := make([]scopedQuestionKey, 0)
	indices := make(map[scopedQuestionKey]int)

	for i, item := range items {
		f := item.Filter
		c := f.Criteria

		if f.Scope.LearnerID <= 0 || c.Kind != question.Card && c.Kind != question.Task || item.Entity.Kind != c.Kind ||
			c.ID < 0 || (c.ID > 0) == (c.ClientKey != "") || c.TagID != 0 || c.AfterID != 0 ||
			item.Opts.Repository.LockForUpdate || item.Opts.Entity.PatchFields != 0 {
			return nil, &ports.CRUDItemError{Index: i, Err: ports.ErrCRUDInvalid}
		}

		targets[i] = questionPutTarget{index: i, id: c.ID}
		if c.ClientKey == "" {
			continue
		}

		key := scopedQuestionKey{owner: f.Scope.LearnerID, value: c.ClientKey}
		if !questionClientKey.MatchString(key.value) {
			return nil, &ports.CRUDItemError{Index: i, Err: ports.ErrCRUDInvalid}
		}

		if _, duplicate := indices[key]; duplicate {
			return nil, &ports.CRUDItemError{Index: i, Err: ports.ErrCRUDConflict}
		}

		keys = append(keys, key)
		indices[key] = i
	}

	slices.SortFunc(keys, func(a, b scopedQuestionKey) int {
		if order := cmp.Compare(a.owner, b.owner); order != 0 {
			return order
		}

		return cmp.Compare(a.value, b.value)
	})

	for _, key := range keys {
		i := indices[key]
		if err := resolveQuestionPutKey(ctx, tx, key, &targets[i]); err != nil {
			return nil, &ports.CRUDItemError{Index: i, Err: err}
		}
	}

	ids := make(map[int64]questionPutTarget, len(targets))
	for _, target := range targets {
		if previous, duplicate := ids[target.id]; duplicate {
			for _, candidate := range []questionPutTarget{previous, target} {
				if candidate.newKey {
					continue
				}

				filter := items[candidate.index].Filter

				filter.Criteria.ID = candidate.id
				if _, err := s.find(ctx, tx, filter, true, false); err != nil {
					return nil, &ports.CRUDItemError{Index: candidate.index, Err: err}
				}
			}

			return nil, &ports.CRUDItemError{Index: target.index, Err: ports.ErrCRUDConflict}
		}

		ids[target.id] = target
	}

	slices.SortFunc(targets, func(a, b questionPutTarget) int { return cmp.Compare(a.id, b.id) })

	return targets, nil
}

func resolveQuestionPutKey(ctx context.Context, tx *sql.Tx, key scopedQuestionKey, target *questionPutTarget) error {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, $2))", "mcp:question:"+key.value, key.owner); err != nil {
		return err
	}

	id, err := findQuestionKey(ctx, tx, key.owner, key.value)
	if errors.Is(err, ports.ErrCRUDNotFound) {
		target.newKey = true
		id, err = allocateCRUDID(ctx, tx, "questions")
	}

	target.id = id

	return err
}

func findQuestionKey(ctx context.Context, tx *sql.Tx, owner learner.ID, key string) (int64, error) {
	var id int64

	err := tx.QueryRowContext(ctx, "SELECT question_id FROM mcp_card_keys WHERE learner_id=$1 AND client_key=$2::uuid", owner, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ports.ErrCRUDNotFound
	}

	return id, err
}

func (s questionCRUD) writeQuestionPut(ctx context.Context, tx *sql.Tx, item questionItem, target questionPutTarget) (question.State, error) {
	item.Filter.Criteria.ID = target.id
	if !target.newKey {
		return s.mutate(ctx, tx, pgReplace, item, target.id, true)
	}

	state, err := s.mutate(ctx, tx, pgCreate, item, target.id, true)
	if err != nil {
		return question.State{}, err
	}

	_, err = tx.ExecContext(ctx, "INSERT INTO mcp_card_keys (learner_id,client_key,question_id) VALUES ($1,$2::uuid,$3)",
		item.Filter.Scope.LearnerID, item.Filter.Criteria.ClientKey, state.ID)

	return state, err
}
