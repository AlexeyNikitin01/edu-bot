package study

import (
	"bot/internal/domain/learner"
	"context"
)

type Practice struct {
	cards  PracticeCards
	review *Review
}

func NewPractice(cards PracticeCards, review *Review) Practice {
	return Practice{cards: cards, review: review}
}

func (p Practice) Topics(ctx context.Context, id learner.ID) ([]Topic, error) {
	return p.cards.Topics(ctx, id)
}

func (p Practice) Next(ctx context.Context, id learner.ID, topic Topic) (Card, error) {
	return p.cards.Pick(ctx, id, topic, 0)
}

func (p Practice) Skip(ctx context.Context, id learner.ID, question int64) (Card, error) {
	current, err := p.Card(ctx, id, question)
	if err != nil {
		return Card{}, err
	}
	return p.cards.Pick(ctx, id, Topic{ID: current.TagID, Name: current.Tag}, current.ID)
}

func (p Practice) Card(ctx context.Context, id learner.ID, question int64) (Card, error) {
	card, err := p.review.Card(ctx, id, question)
	if err != nil {
		return Card{}, err
	}
	if !card.Task {
		return Card{}, ErrNotFound
	}
	return card, nil
}

func (p Practice) Rate(ctx context.Context, id learner.ID, question int64, correct bool, event string) (Card, error) {
	card, err := p.Card(ctx, id, question)
	if err != nil {
		return Card{}, err
	}
	_, err = p.review.Rate(ctx, id, Rating{QuestionID: question, Correct: correct, Event: event, Practice: true})
	return card, err
}

func (p Practice) Toggle(ctx context.Context, id learner.ID, question int64) (Card, error) {
	if _, err := p.Card(ctx, id, question); err != nil {
		return Card{}, err
	}
	if err := p.review.Toggle(ctx, id, question); err != nil {
		return Card{}, err
	}
	return p.Card(ctx, id, question)
}

func (p Practice) Drop(ctx context.Context, id learner.ID, question int64) (Card, error) {
	card, err := p.Card(ctx, id, question)
	if err != nil {
		return Card{}, err
	}
	return card, p.review.repo.Drop(ctx, id, question)
}
