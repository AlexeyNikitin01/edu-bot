package study

import (
	"context"
	"errors"
	"testing"

	"bot/internal/ports"
)

type synthFunc func(context.Context, string) ([]byte, error)

func (s synthFunc) Synthesize(ctx context.Context, text string) ([]byte, error) {
	return s(ctx, text)
}

func TestPrepareCardAudio(t *testing.T) {
	for _, tt := range []struct {
		name      string
		stage     ports.AudioStage
		enabled   bool
		task      bool
		saturated bool
		wantText  string
		wantErr   error
	}{
		{"вопрос", ports.QuestionAudio, true, false, false, "Вопрос", nil},
		{"ответ", ports.AnswerAudio, true, false, false, "Answer", nil},
		{"выключено", ports.QuestionAudio, false, false, false, "", nil},
		{"задача", ports.QuestionAudio, true, true, false, "", nil},
		{"лимит", ports.AnswerAudio, true, false, true, "", ports.ErrAudioUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var utterance string
			audio := NewCardAudio(synthFunc(func(_ context.Context, text string) ([]byte, error) {
				utterance = text
				return []byte("voice"), nil
			}))

			if tt.saturated {
				for range 4 {
					audio.slots <- struct{}{}
				}
			}

			card := ports.Card{Text: "Вопрос", Answer: "Answer", AudioEnabled: tt.enabled, Task: tt.task}
			data, err := audio.Prepare(t.Context(), card, tt.stage)
			if utterance != tt.wantText || (len(data) != 0) != (tt.wantText != "") || !errors.Is(err, tt.wantErr) {
				t.Fatalf("озвучено %q, байт %d, ошибка %v", utterance, len(data), err)
			}
		})
	}
}
