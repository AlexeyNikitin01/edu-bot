package study

import (
	"bot/internal/ports"
	"context"
)

type CardAudio struct {
	speech ports.SpeechSynthesizer
	slots  chan struct{}
}

func NewCardAudio(speech ports.SpeechSynthesizer) *CardAudio {
	return &CardAudio{speech: speech, slots: make(chan struct{}, 4)}
}

func (a *CardAudio) Prepare(ctx context.Context, card ports.Card, stage ports.AudioStage) ([]byte, error) {
	if a == nil || !card.AudioEnabled || card.Task {
		return nil, nil
	}

	var text string

	switch stage {
	case ports.QuestionAudio:
		text = card.Text
	case ports.AnswerAudio:
		text = card.Answer
	default:
		return nil, nil
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return nil, ports.ErrAudioUnavailable
	}

	return a.speech.Synthesize(ctx, text)
}
