package learner

import "errors"

type ID int64

var ErrInvalidID = errors.New("недопустимый идентификатор учащегося")

type Learner struct {
	id      ID
	blocked bool
}

func Restore(id ID, blocked bool) (Learner, error) {
	if id <= 0 {
		return Learner{}, ErrInvalidID
	}

	return Learner{id: id, blocked: blocked}, nil
}

func (l Learner) ID() ID { return l.id }

func (l Learner) Blocked() bool { return l.blocked }
