package catalog

import (
	"context"
	"errors"
	"testing"

	"bot/internal/domain/learner"
)

type stubMCPFinder func(context.Context, learner.ID) (learner.Learner, bool, error)

func (f stubMCPFinder) Find(ctx context.Context, id learner.ID) (learner.Learner, bool, error) {
	return f(ctx, id)
}

func TestMCPAccess(t *testing.T) {
	active, _ := learner.Restore(42, false)
	blocked, _ := learner.Restore(42, true)
	other, _ := learner.Restore(43, false)
	readErr := errors.New("ошибка чтения")

	for _, tt := range []struct {
		name             string
		id               learner.ID
		person           learner.Learner
		found            bool
		readErr, wantErr error
	}{
		{"active", 42, active, true, nil, nil},
		{"invalid id", 0, active, true, nil, ErrMCPUnauthorized},
		{"absent", 42, learner.Learner{}, false, nil, ErrMCPUnauthorized},
		{"blocked", 42, blocked, true, nil, ErrMCPUnauthorized},
		{"unexpected learner", 42, other, true, nil, ErrMCPUnauthorized},
		{"store error", 42, learner.Learner{}, false, readErr, readErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			access := NewMCPAccess(stubMCPFinder(func(ctx context.Context, id learner.ID) (learner.Learner, bool, error) {
				if ctx != t.Context() || id != tt.id || tt.id <= 0 {
					t.Fatal("unexpected learner read")
				}

				return tt.person, tt.found, tt.readErr
			}))

			scope, err := access.Scope(t.Context(), tt.id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			wantID := tt.id
			if tt.wantErr != nil {
				wantID = 0
			}

			if scope.LearnerID != wantID {
				t.Fatalf("scope ID = %d, want %d", scope.LearnerID, wantID)
			}
		})
	}
}
