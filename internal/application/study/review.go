package study

import (
	"context"
	"errors"
	"sync"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/ports"
)

var ErrStale = errors.New("карточка уже не ожидает эту оценку")

type Review struct {
	repo         ports.Reviews
	reservations ports.Reservations
	now          func() time.Time
	random       func(int) int
	locks        [64]sync.Mutex
	events       sync.Mutex
	seen         map[eventKey]progress.State
	order        []eventKey
}

type eventKey struct {
	learner learner.ID
	event   string
}

func NewReview(repo ports.Reviews, reservations ports.Reservations, now func() time.Time, random func(int) int) *Review {
	return &Review{repo: repo, reservations: reservations, now: now, random: random, seen: make(map[eventKey]progress.State)}
}

func (r *Review) Card(ctx context.Context, id learner.ID, question int64) (ports.Card, error) {
	return r.repo.Card(ctx, id, question)
}

func (r *Review) Rate(ctx context.Context, id learner.ID, rating ports.Rating) (progress.State, error) {
	m := &r.locks[uint64(id)%uint64(len(r.locks))]
	m.Lock()
	defer m.Unlock()

	key := eventKey{id, rating.Event}
	if prior, ok := r.observed(key); ok {
		return prior, nil
	}

	var claim ports.Claim

	if !rating.Practice {
		var err error

		claim, err = r.reservations.Current(ctx, id)
		if err != nil {
			return progress.State{}, err
		}
	}

	if rating.Owner != "" && (claim.Owner != rating.Owner || claim.QuestionID != rating.QuestionID) {
		return progress.State{}, ErrStale
	}

	now := r.now()

	state, err := r.repo.Apply(ctx, id, rating, func(s progress.State, correct bool) (progress.State, error) {
		return s.Rated(now, correct, r.random)
	})
	if err != nil {
		return progress.State{}, err
	}

	r.remember(key, state)

	if claim.Owner != "" && (claim.QuestionID == 0 || rating.Owner == claim.Owner) {
		_ = r.reservations.Release(ctx, id, claim)
	}

	return state, nil
}

func (r *Review) Next(ctx context.Context, id learner.ID) (time.Time, error) {
	claim, err := r.reservations.Current(ctx, id)
	if err != nil {
		return time.Time{}, err
	}

	next, err := r.Nearest(ctx, id)
	if err != nil || claim.Owner == "" {
		return next, err
	}

	return next, r.reservations.Release(ctx, id, claim)
}

func (r *Review) Nearest(ctx context.Context, id learner.ID) (time.Time, error) {
	return r.repo.Nearest(ctx, id, r.now())
}

func (r *Review) Drop(ctx context.Context, id learner.ID, question int64, owner string) error {
	claim, err := r.reservations.Current(ctx, id)
	if err != nil {
		return err
	}

	if owner != "" && (claim.Owner != owner || claim.QuestionID != question) {
		return ErrStale
	}

	if err = r.repo.Drop(ctx, id, question); err != nil {
		return err
	}

	if claim.Owner != "" && (claim.QuestionID == 0 || claim.Owner == owner) {
		_ = r.reservations.Release(ctx, id, claim)
	}

	return nil
}

func (r *Review) Toggle(ctx context.Context, id learner.ID, question int64) error {
	return r.repo.Toggle(ctx, id, question)
}

func (r *Review) observed(key eventKey) (progress.State, bool) {
	if key.event == "" {
		return progress.State{}, false
	}

	r.events.Lock()
	defer r.events.Unlock()

	state, found := r.seen[key]

	return state, found
}

func (r *Review) remember(key eventKey, state progress.State) {
	if key.event == "" {
		return
	}

	r.events.Lock()
	defer r.events.Unlock()

	const window = 4096
	if len(r.order) == window {
		delete(r.seen, r.order[0])
		r.order = r.order[1:]
	}

	r.seen[key] = state
	r.order = append(r.order, key)
}
