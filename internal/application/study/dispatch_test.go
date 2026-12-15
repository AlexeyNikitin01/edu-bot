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

func (dispatchCards) DueLearners(context.Context, time.Time) ([]learner.ID, error) {
	return []learner.ID{21}, nil
}
func (dispatchCards) DueCard(context.Context, learner.ID, time.Time) (ports.Card, error) {
	return ports.Card{ID: 7}, nil
}

type memoryReservations struct {
	mu    sync.Mutex
	claim ports.Claim
}

func (r *memoryReservations) Acquire(_ context.Context, _ learner.ID, claim ports.Claim) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.claim.Owner != "" {
		return false, nil
	}

	r.claim = claim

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
