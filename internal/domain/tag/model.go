package tag

import (
	"errors"
	"strings"
)

var (
	ErrInvalidTopic = errors.New("недопустимый тег")
	ErrDeletedTopic = errors.New("тег удалён")
)

type TopicState struct {
	ID      int64
	Name    string
	Paused  bool
	Deleted bool
}

type Topic struct {
	state TopicState
}

func NewTopic(name string) (*Topic, error) {
	t := &Topic{}
	if err := t.Rename(name); err != nil {
		return nil, err
	}

	return t, nil
}

func RestoreTopic(state TopicState) (*Topic, error) {
	if state.ID <= 0 || strings.TrimSpace(state.Name) == "" {
		return nil, ErrInvalidTopic
	}

	return &Topic{state: state}, nil
}

func (t *Topic) State() TopicState {
	return t.state
}

func (t *Topic) Rename(name string) error {
	if t.state.Deleted {
		return ErrDeletedTopic
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return ErrInvalidTopic
	}

	t.state.Name = name

	return nil
}

func (t *Topic) SetPaused(paused bool) error {
	if t.state.Deleted {
		return ErrDeletedTopic
	}

	t.state.Paused = paused

	return nil
}

func (t *Topic) Delete() {
	t.state.Deleted = true
}
