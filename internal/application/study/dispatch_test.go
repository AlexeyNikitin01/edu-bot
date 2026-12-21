package study

import (
	"context"
	"sync"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type dispatchCards struct{}

func (dispatchCards) RecordShown(context.Context, learner.ID, ports.Card) error { return nil }

func (dispatchCards) DueLearners(context.Context, time.Time) ([]learner.ID, error) {
	return []learner.ID{21}, nil
}

func (dispatchCards) DueCard(context.Context, learner.ID, time.Time, int64) (ports.Card, error) {
	return ports.Card{ID: 7}, nil
}

type memoryReservations struct {
	mu    sync.Mutex
	claim ports.Claim
}

func (r *memoryReservations) Replace(_ context.Context, _ learner.ID, current, next ports.Claim) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.claim != current {
		return false, nil
	}

	r.claim = next

	return true, nil
}
func (r *memoryReservations) Current(context.Context, learner.ID) (ports.Claim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.claim, nil
}
func (r *memoryReservations) Release(_ context.Context, _ learner.ID, claim ports.Claim) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.claim == claim {
		r.claim = ports.Claim{}
	}

	return nil
}

type deliveryFunc func(context.Context, learner.ID, ports.Card, string) ports.SendOutcome

func (f deliveryFunc) Send(ctx context.Context, id learner.ID, card ports.Card, owner string) ports.SendOutcome {
	return f(ctx, id, card, owner)
}

func TestDispatchOutcomes(t *testing.T) {
	for _, tt := range []struct {
		name    string
		outcome ports.SendOutcome
		waiting bool
	}{
		{"доставлена", ports.Sent, true}, {"отклонена", ports.Rejected, false}, {"неизвестна", ports.Unknown, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &memoryReservations{}
			d := NewDispatch(dispatchCards{}, repo, deliveryFunc(func(_ context.Context, _ learner.ID, _ ports.Card, owner string) ports.SendOutcome {
				if owner == "" {
					t.Error("нет владельца резерва")
				}

				return tt.outcome
			}), time.Now)
			err := d.Run(t.Context())

			claim, _ := repo.Current(t.Context(), 21)
			if (claim.Owner != "") != tt.waiting || (err == nil) != (tt.outcome == ports.Sent) {
				t.Fatalf("резерв %+v, ошибка %v", claim, err)
			}
		})
	}
}

func TestSendNextRestoresPendingCardOnRejection(t *testing.T) {
	active := ports.Claim{QuestionID: 8, Owner: "previous"}
	repo := &memoryReservations{claim: active}
	d := NewDispatch(dispatchCards{}, repo, deliveryFunc(func(_ context.Context, _ learner.ID, card ports.Card, owner string) ports.SendOutcome {
		claim, _ := repo.Current(t.Context(), 21)
		if card.ID != 7 || claim != (ports.Claim{QuestionID: card.ID, Owner: owner}) || owner == active.Owner {
			t.Errorf("карточка %+v, резерв %+v", card, claim)
		}
		return ports.Rejected
	}), time.Now)

	sent, err := d.SendNext(t.Context(), 21)
	claim, _ := repo.Current(t.Context(), 21)
	if sent || err == nil || claim != active {
		t.Fatalf("отправка %v, ошибка %v, резерв %+v", sent, err, claim)
	}
}
