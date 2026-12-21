package postgres_test

import (
	"errors"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/domain/learner"
	"bot/internal/ports"
)

func TestPostgresTagAudio(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	exec("INSERT INTO users_questions (question_id,user_id) VALUES (1,22)")

	catalog := postgres.NewCatalogStore(conn, nil)

	for _, tt := range []struct {
		name    string
		learner learner.ID
		tag     int64
		set     *bool
		want    bool
		err     error
	}{
		{"по умолчанию", 21, 1, nil, false, nil},
		{"включение", 21, 1, new(true), true, nil},
		{"повторное включение", 21, 1, new(true), true, nil},
		{"общий тег второго учащегося", 22, 1, nil, false, nil},
		{"чужой тег", 22, 2, new(true), false, ports.ErrMissing},
		{"выключение", 21, 1, new(false), false, nil},
		{"повторное выключение", 21, 1, new(false), false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set != nil {
				err := catalog.SetTagAudio(ctx, tt.learner, tt.tag, *tt.set)
				if !errors.Is(err, tt.err) {
					t.Fatalf("запись: %v", err)
				}
			}

			got, err := catalog.TagAudio(ctx, tt.learner, tt.tag)
			if !errors.Is(err, tt.err) || got != tt.want {
				t.Fatalf("чтение: %t, %v", got, err)
			}
		})
	}
}
