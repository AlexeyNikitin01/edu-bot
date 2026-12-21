package ports

import (
	"context"
	"errors"

	"bot/internal/domain/learner"
)

var (
	ErrAudioUnavailable   = errors.New("озвучивание недоступно")
	ErrAudioLanguage      = errors.New("язык карточки не удалось определить или озвучить")
	ErrAudioConfiguration = errors.New("локальный синтез для этого языка не настроен")
)

type TagAudioSettings interface {
	TagAudio(context.Context, learner.ID, int64) (bool, error)
	SetTagAudio(context.Context, learner.ID, int64, bool) error
}

type AudioStage uint8

const (
	QuestionAudio AudioStage = iota + 1
	AnswerAudio
)

type SpeechSynthesizer interface {
	Synthesize(context.Context, string) ([]byte, error)
}
