package progress

import (
	"math"
	"time"
)

func (s State) Rated(now time.Time, correct bool, random func(int) int) (State, error) {
	if now.IsZero() || s.Series < 0 || s.Correct < 0 || s.Wrong < 0 {
		return State{}, ErrInvalidProgress
	}

	if !correct {
		if s.Wrong == math.MaxInt64 {
			return State{}, ErrInvalidProgress
		}

		s.Wrong++
		s.Series = 0
		s.Next = now.Add(time.Second)

		return s, nil
	}

	if s.Series == math.MaxInt64 || s.Correct == math.MaxInt64 || random == nil {
		return State{}, ErrInvalidProgress
	}

	s.Series++
	s.Correct++

	interval, err := reviewInterval(s.Series, random)
	if err != nil {
		return State{}, err
	}

	s.Next = now.Add(interval)

	return s, nil
}

func reviewInterval(series int64, random func(int) int) (time.Duration, error) {
	type interval struct {
		base  time.Duration
		units int
		unit  time.Duration
	}

	settings := [...]interval{
		{time.Hour, 5, time.Minute}, {2 * time.Hour, 10, time.Minute}, {4 * time.Hour, 20, time.Minute},
		{12 * time.Hour, 60, time.Minute}, {72 * time.Hour, 6, time.Hour}, {168 * time.Hour, 12, time.Hour},
	}

	var selected interval
	if series <= int64(len(settings)) {
		selected = settings[series-1]
	} else {
		multiplier := math.Floor(math.Pow(1.5, float64(series-6)))
		if multiplier > float64((math.MaxInt64-12*time.Hour)/(168*time.Hour)) {
			return 0, ErrInvalidProgress
		}

		selected = interval{168 * time.Hour * time.Duration(multiplier), 12, time.Hour}
	}

	value := random(selected.units*2 + 1)
	if value < 0 || value > 2*selected.units {
		return 0, ErrInvalidProgress
	}

	return selected.base + time.Duration(value-selected.units)*selected.unit, nil
}
