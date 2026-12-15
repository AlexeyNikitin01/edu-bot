package study

import (
	"bot/internal/domain/learner"
	"context"
	"errors"
	"testing"
	"time"
)

type practiceFake struct {
	topic    Topic
	excluded int64
	empty    bool
}

func (f *practiceFake) Topics(context.Context, learner.ID) ([]Topic, error) {
	return []Topic{{ID: 4, Name: "Go"}}, nil
}
func (f *practiceFake) Pick(_ context.Context, _ learner.ID, topic Topic, excluded int64) (Card, error) {
	f.topic, f.excluded = topic, excluded
	if f.empty {
		return Card{}, ErrNotFound
	}
	return Card{ID: 8, TagID: 4, Task: true}, nil
}

type practiceReviewFake struct{ Reviews }

func (practiceReviewFake) Card(_ context.Context, _ learner.ID, q int64) (Card, error) {
	return Card{ID: q, TagID: 4, Tag: "Go", Task: q == 7}, nil
}

func TestPracticeUsesCurrentTopic(t *testing.T) {
	f := &practiceFake{}
	p := NewPractice(f, NewReview(practiceReviewFake{}, nil, time.Now, nil))
	q, err := p.Skip(t.Context(), 21, 7)
	if err != nil || q.ID != 8 || f.excluded != 7 || f.topic.ID != 4 {
		t.Fatalf("задача %+v, ошибка %v", q, err)
	}
	if _, err = p.Skip(t.Context(), 21, 6); !errors.Is(err, ErrNotFound) {
		t.Fatalf("обычная карточка: %v", err)
	}
	f.empty = true
	if _, err = p.Next(t.Context(), 21, Topic{Name: "Go"}); !errors.Is(err, ErrNotFound) || f.topic.Name != "Go" {
		t.Fatalf("пустая тема: %v", err)
	}
}
