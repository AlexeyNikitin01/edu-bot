package study

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

var (
	ErrDeliveryUnknown = errors.New("результат доставки неизвестен")
	ErrCardPending     = errors.New("карточка уже ожидает ответа")
)

type Dispatch struct {
	cards        ports.DueCards
	reservations ports.Reservations
	delivery     ports.Delivery
	now          func() time.Time
}

func NewDispatch(cards ports.DueCards, reservations ports.Reservations, delivery ports.Delivery, now func() time.Time) Dispatch {
	return Dispatch{cards: cards, reservations: reservations, delivery: delivery, now: now}
}

func (d Dispatch) Run(ctx context.Context) error {
	now := d.now()

	ids, err := d.cards.DueLearners(ctx, now)
	if err != nil {
		return err
	}

	jobs := make(chan learner.ID)

	var (
		workers  sync.WaitGroup
		failures sync.Mutex
		result   error
	)

	for range min(8, len(ids)) {
		workers.Go(func() {
			for id := range jobs {
				if _, err := d.send(ctx, id, now, false); err != nil && !errors.Is(err, ErrCardPending) {
					failures.Lock()
					result = errors.Join(result, err)
					failures.Unlock()
				}
			}
		})
	}

feed:
	for _, id := range ids {
		select {
		case <-ctx.Done():
			break feed
		case jobs <- id:
		}
	}

	close(jobs)
	workers.Wait()

	return errors.Join(result, ctx.Err())
}

func (d Dispatch) SendDue(ctx context.Context, id learner.ID) (bool, error) {
	return d.send(ctx, id, d.now(), false)
}

func (d Dispatch) SendNext(ctx context.Context, id learner.ID) (bool, error) {
	return d.send(ctx, id, d.now(), true)
}

func (d Dispatch) send(ctx context.Context, id learner.ID, now time.Time, replacePending bool) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}

	active, err := d.reservations.Current(ctx, id)
	if err != nil {
		return false, err
	}
	if active.Owner != "" && !replacePending {
		return false, ErrCardPending
	}

	card, err := d.cards.DueCard(ctx, id, now, active.QuestionID)
	if errors.Is(err, ports.ErrNotFound) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	var token [12]byte
	if _, err = rand.Read(token[:]); err != nil {
		return false, err
	}

	claim := ports.Claim{Owner: base64.RawURLEncoding.EncodeToString(token[:]), QuestionID: card.ID}

	won, err := d.reservations.Replace(ctx, id, active, claim)
	if err != nil {
		return false, err
	}
	if !won {
		return false, ErrCardPending
	}

	switch d.delivery.Send(ctx, id, card, claim.Owner) {
	case ports.Sent:
		record, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()

		return true, d.cards.RecordShown(record, id, card)
	case ports.Rejected:
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()

		if active.Owner == "" {
			err = d.reservations.Release(release, id, claim)
		} else {
			_, err = d.reservations.Replace(release, id, claim, active)
		}
		return false, errors.Join(errors.New("telegram отклонил отправку"), err)
	default:
		return false, ErrDeliveryUnknown
	}
}
