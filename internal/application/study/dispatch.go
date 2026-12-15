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

var ErrDeliveryUnknown = errors.New("результат доставки неизвестен")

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
				if err := d.send(ctx, id, now); err != nil {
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

func (d Dispatch) send(ctx context.Context, id learner.ID, now time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if active, err := d.reservations.Current(ctx, id); err != nil || active.Owner != "" {
		return err
	}

	card, err := d.cards.DueCard(ctx, id, now)
	if errors.Is(err, ports.ErrNotFound) {
		return nil
	}

	if err != nil {
		return err
	}

	var token [12]byte
	if _, err = rand.Read(token[:]); err != nil {
		return err
	}

	claim := ports.Claim{Owner: base64.RawURLEncoding.EncodeToString(token[:]), QuestionID: card.ID}

	won, err := d.reservations.Acquire(ctx, id, claim)
	if err != nil || !won {
		return err
	}

	switch d.delivery.Send(ctx, id, card, claim.Owner) {
	case ports.Sent:
		return nil
	case ports.Rejected:
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()

		return errors.Join(errors.New("telegram отклонил отправку"), d.reservations.Release(release, id, claim))
	default:
		return ErrDeliveryUnknown
	}
}
