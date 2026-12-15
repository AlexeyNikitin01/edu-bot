package enrollment

import (
	"bot/internal/domain/learner"
	"context"
	"errors"
	"fmt"
)

var (
	ErrBlocked      = errors.New("учащийся заблокирован")
	ErrChatRequired = errors.New("для регистрации нужен чат")
	ErrRegistration = errors.New("не удалось зарегистрировать учащегося")
)

type Service struct {
	learners Learners
}

func New(learners Learners) Service {
	return Service{learners: learners}
}

func (s Service) Identify(ctx context.Context, data Registration) (learner.Learner, error) {
	if data.ID <= 0 {
		return learner.Learner{}, learner.ErrInvalidID
	}
	person, found, err := s.learners.Find(ctx, data.ID)
	if err != nil {
		return learner.Learner{}, err
	}
	if !found {
		if data.ChatID == 0 {
			return learner.Learner{}, ErrChatRequired
		}
		person, err = s.learners.Register(ctx, data)
		if err != nil {
			return learner.Learner{}, fmt.Errorf("%w: %w", ErrRegistration, err)
		}
	}
	if person.Blocked() {
		return learner.Learner{}, ErrBlocked
	}
	return person, nil
}
