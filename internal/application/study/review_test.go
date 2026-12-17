package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/ports"
)

type reviewFake struct {
	ports.Reviews
	calls int
}

func (r *reviewFake) Apply(_ context.Context, id learner.ID, rating ports.Rating, rate func(progress.State, bool) (progress.State, error)) (progress.State, error) {
	r.calls++
	return rate(progress.State{LearnerID: id, QuestionID: rating.QuestionID}, rating.Correct)
}

func TestRateIgnoresRepeatedEventAndStaleClaim(t *testing.T) {
	repo := &reviewFake{}
	reservations := &memoryReservations{claim: ports.Claim{Owner: "token", QuestionID: 7}}
	result := NewReview(repo, reservations, time.Now, func(n int) int { return n / 2 })
	first := ports.Rating{QuestionID: 7, Correct: true, Event: "old", Owner: "token"}

	a, err := result.Rate(t.Context(), 21, first)
	if err != nil {
		t.Fatal(err)
	}

	b, err := result.Rate(t.Context(), 21, first)
	if err != nil || a != b || repo.calls != 1 {
		t.Fatalf("повтор: %+v %v, записей %d", b, err, repo.calls)
	}

	first.Event = "new"
	if _, err = result.Rate(t.Context(), 21, first); !errors.Is(err, ErrStale) || repo.calls != 1 {
		t.Fatalf("устаревшая оценка принята: %v", err)
	}
}
