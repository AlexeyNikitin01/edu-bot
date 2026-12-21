package telemetry

import (
	"context"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/ports"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const (
	ReviewQuestion Operation = RedisDraft + 1 + iota
	DispatchQuestions
	SendQuestion
	ReviewPostgres
	ReviewRedis
)

const (
	PracticeTask Operation = PostgresCatalog + 1 + iota
	PracticePostgres
)

const (
	ReadTagAudio Operation = PracticePostgres + 1 + iota
	WriteTagAudio
	SynthesizeCardAudio
	SendCardAudio
)

func (r *Recorder) WrapTagAudio(next ports.TagAudioSettings) ports.TagAudioSettings {
	return observedTagAudio{recorder: r, next: next}
}

type observedTagAudio struct {
	recorder *Recorder
	next     ports.TagAudioSettings
}

func (o observedTagAudio) TagAudio(ctx context.Context, id learner.ID, tagID int64) (bool, error) {
	return observeCRUD(ctx, o.recorder, nameOf(ReadTagAudio), "", func(ctx context.Context) (bool, error) {
		return o.next.TagAudio(ctx, id, tagID)
	})
}

func (o observedTagAudio) SetTagAudio(ctx context.Context, id learner.ID, tagID int64, enabled bool) error {
	return o.recorder.Observe(ctx, WriteTagAudio, func(ctx context.Context) error {
		return o.next.SetTagAudio(ctx, id, tagID, enabled)
	})
}

func (r *Recorder) WrapSpeech(next ports.SpeechSynthesizer) ports.SpeechSynthesizer {
	return observedSpeech{recorder: r, next: next}
}

type observedSpeech struct {
	recorder *Recorder
	next     ports.SpeechSynthesizer
}

func (o observedSpeech) Synthesize(ctx context.Context, text string) ([]byte, error) {
	return observeCRUD(ctx, o.recorder, nameOf(SynthesizeCardAudio), "", func(ctx context.Context) ([]byte, error) {
		data, err := o.next.Synthesize(ctx, text)
		recordAudioFailure(ctx, err, "synthesis")

		return data, err
	})
}

func recordAudioFailure(ctx context.Context, err error, fallback string) {
	var reason string

	switch {
	case err == nil:
		return
	case errors.Is(err, context.DeadlineExceeded):
		reason = "timeout"
	case errors.Is(err, context.Canceled):
		reason = "canceled"
	case errors.Is(err, ports.ErrAudioLanguage):
		reason = "language"
	case errors.Is(err, ports.ErrAudioConfiguration):
		reason = "configuration"
	default:
		reason = fallback
	}

	trace.SpanFromContext(ctx).SetAttributes(attribute.String("audio.failure", reason))
}
