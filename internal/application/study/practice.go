package study

import (
	"context"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type Practice struct {
	cards  ports.PracticeCards
	review *Review
}

func NewPractice(cards ports.PracticeCards, review *Review) Practice {
	return Practice{cards: cards, review: review}
}

func (p Practice) Topics(ctx context.Context, id learner.ID) ([]ports.Topic, error) {
	return p.cards.Topics(ctx, id)
}

func (p Practice) Next(ctx context.Context, id learner.ID, topic ports.Topic) (ports.Card, error) {
	return p.cards.Pick(ctx, id, topic, 0)
}

func (p Practice) Skip(ctx context.Context, id learner.ID, question int64) (ports.Card, error) {
	current, err := p.Card(ctx, id, question)
	if err != nil {
		return ports.Card{}, err
	}

	return p.cards.Pick(ctx, id, ports.Topic{ID: current.TagID, Name: current.Tag}, current.ID)
}

func (p Practice) Card(ctx context.Context, id learner.ID, question int64) (ports.Card, error) {
	card, err := p.review.Card(ctx, id, question)
	if err != nil {
		return ports.Card{}, err
	}

	if !card.Task {
		return ports.Card{}, ports.ErrNotFound
	}

	return card, nil
}

func (p Practice) Rate(ctx context.Context, id learner.ID, question int64, correct bool, event string) (ports.Card, error) {
	card, err := p.Card(ctx, id, question)
	if err != nil {
		return ports.Card{}, err
	}

	_, err = p.review.Rate(ctx, id, ports.Rating{QuestionID: question, Correct: correct, Event: event, Practice: true})

	return card, err
}

func (p Practice) Toggle(ctx context.Context, id learner.ID, question int64) (ports.Card, error) {
	if _, err := p.Card(ctx, id, question); err != nil {
		return ports.Card{}, err
	}

	if err := p.review.Toggle(ctx, id, question); err != nil {
		return ports.Card{}, err
	}

	return p.Card(ctx, id, question)
}

func (p Practice) Drop(ctx context.Context, id learner.ID, question int64) (ports.Card, error) {
	card, err := p.Card(ctx, id, question)
	if err != nil {
		return ports.Card{}, err
	}

	return card, p.review.repo.Drop(ctx, id, question)
}
