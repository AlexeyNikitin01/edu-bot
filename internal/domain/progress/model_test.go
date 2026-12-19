package progress

import (
	"bot/internal/domain/learner"
	"testing"
	"time"
)

func TestInitial(t *testing.T) {
	for _, tt := range []struct {
		name  string
		id    int64
		valid bool
	}{{"активный новый прогресс", 21, true}, {"нет учащегося", 0, false}} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Unix(100, 0)

			state, err := Initial(learner.ID(tt.id), now)
			if (err == nil) != tt.valid {
				t.Fatalf("ошибка: %v", err)
			}

			if tt.valid && (!state.Active || !state.Next.Equal(now.Add(5*time.Minute)) ||
				state.Correct != 0 || state.Wrong != 0 || state.Series != 0 || state.Paused || state.Deleted) {
				t.Fatalf("состояние: %+v", state)
			}
		})
	}
}
