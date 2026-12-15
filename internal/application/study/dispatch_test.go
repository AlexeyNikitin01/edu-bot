package study

import (
	"bot/internal/domain/learner"
	"context"
	"sync"
	"testing"
	"time"
)

type dispatchCards struct{}

func (dispatchCards) DueLearners(context.Context, time.Time) ([]learner.ID, error) {
	return []learner.ID{21}, nil
}
func (dispatchCards) DueCard(context.Context, learner.ID, time.Time) (Card, error) {
	return Card{ID: 7}, nil
}

type memoryReservations struct {
	mu    sync.Mutex
	claim Claim
}

func (r *memoryReservations) Acquire(_ context.Context, _ learner.ID, claim Claim) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.claim.Owner != "" {
		return false, nil
	}
	r.claim = claim
	return true, nil
}
func (r *memoryReservations) Current(context.Context, learner.ID) (Claim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.claim, nil
}
func (r *memoryReservations) Release(_ context.Context, _ learner.ID, claim Claim) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.claim == claim {
		r.claim = Claim{}
	}
	return nil
}

type deliveryFunc func(context.Context, learner.ID, Card, string) SendOutcome

func (f deliveryFunc) Send(ctx context.Context, id learner.ID, card Card, owner string) SendOutcome {
	return f(ctx, id, card, owner)
}

func TestDispatchOutcomes(t *testing.T) {
	for _, tt := range []struct {
		name    string
		outcome SendOutcome
		waiting bool
	}{
		{"доставлена", Sent, true}, {"отклонена", Rejected, false}, {"неизвестна", Unknown, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &memoryReservations{}
			d := NewDispatch(dispatchCards{}, repo, deliveryFunc(func(_ context.Context, _ learner.ID, _ Card, owner string) SendOutcome {
				if owner == "" {
					t.Error("нет владельца резерва")
				}
				return tt.outcome
			}), time.Now)
			err := d.Run(t.Context())
			claim, _ := repo.Current(t.Context(), 21)
			if (claim.Owner != "") != tt.waiting || (err == nil) != (tt.outcome == Sent) {
				t.Fatalf("резерв %+v, ошибка %v", claim, err)
			}
		})
	}
}
