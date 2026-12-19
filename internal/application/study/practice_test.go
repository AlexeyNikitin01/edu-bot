package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type practiceFake struct {
	topic    ports.Topic
	excluded int64
	empty    bool
}

func (f *practiceFake) Topics(context.Context, learner.ID) ([]ports.Topic, error) {
	return []ports.Topic{{ID: 4, Name: "Go"}}, nil
}
func (f *practiceFake) Pick(_ context.Context, _ learner.ID, topic ports.Topic, excluded int64) (ports.Card, error) {
	f.topic, f.excluded = topic, excluded
	if f.empty {
		return ports.Card{}, ports.ErrNotFound
	}

	return ports.Card{ID: 8, TagID: 4, Task: true}, nil
}

type practiceReviewFake struct{ ports.Reviews }

func (practiceReviewFake) Card(_ context.Context, _ learner.ID, q int64) (ports.Card, error) {
	return ports.Card{ID: q, TagID: 4, Tag: "Go", Task: q == 7}, nil
}

func TestPracticeUsesCurrentTopic(t *testing.T) {
	f := &practiceFake{}
	p := NewPractice(f, NewReview(practiceReviewFake{}, nil, time.Now, nil))

	q, err := p.Skip(t.Context(), 21, 7)
	if err != nil || q.ID != 8 || f.excluded != 7 || f.topic.ID != 4 {
		t.Fatalf("задача %+v, ошибка %v", q, err)
	}

	if _, err = p.Skip(t.Context(), 21, 6); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("обычная карточка: %v", err)
	}

	f.empty = true
	if _, err = p.Next(t.Context(), 21, ports.Topic{Name: "Go"}); !errors.Is(err, ports.ErrNotFound) || f.topic.Name != "Go" {
		t.Fatalf("пустая тема: %v", err)
	}
}
