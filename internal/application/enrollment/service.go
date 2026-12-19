package enrollment

import (
	"context"
	"errors"
	"fmt"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

var (
	ErrBlocked      = errors.New("учащийся заблокирован")
	ErrChatRequired = errors.New("для регистрации нужен чат")
	ErrRegistration = errors.New("не удалось зарегистрировать учащегося")
)

type Service struct {
	learners ports.Learners
}

func New(learners ports.Learners) Service {
	return Service{learners: learners}
}

func (s Service) Identify(ctx context.Context, data ports.Registration) (learner.Learner, error) {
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
