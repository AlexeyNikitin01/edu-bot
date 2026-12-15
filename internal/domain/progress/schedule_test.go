package progress

import (
	"testing"
	"time"
)

func TestScheduleBoundaries(t *testing.T) {
	tests := []struct {
		series       int64
		base, spread time.Duration
	}{
		{1, time.Hour, 5 * time.Minute}, {2, 2 * time.Hour, 10 * time.Minute}, {3, 4 * time.Hour, 20 * time.Minute},
		{4, 12 * time.Hour, time.Hour}, {5, 72 * time.Hour, 6 * time.Hour}, {6, 168 * time.Hour, 12 * time.Hour},
		{7, 168 * time.Hour, 12 * time.Hour}, {8, 336 * time.Hour, 12 * time.Hour},
	}
	now := time.Unix(100, 0)

	for _, tt := range tests {
		t.Run(tt.base.String(), func(t *testing.T) {
			for _, edge := range []int{-1, 1} {
				s, err := (State{Series: tt.series - 1, Correct: 10}).Rated(now, true, func(n int) int {
					if edge < 0 {
						return 0
					}

					return n - 1
				})
				if err != nil || s.Series != tt.series || s.Correct != 11 || !s.Next.Equal(now.Add(tt.base+time.Duration(edge)*tt.spread)) {
					t.Fatalf("серия %d: %+v %v", tt.series, s, err)
				}
			}
		})
	}

	s, err := (State{Series: 3, Wrong: 2, Correct: 5}).Rated(now, false, nil)
	if err != nil || s.Series != 0 || s.Wrong != 3 || s.Correct != 5 || !s.Next.Equal(now.Add(time.Second)) {
		t.Fatalf("после ошибки: %+v %v", s, err)
	}
}
