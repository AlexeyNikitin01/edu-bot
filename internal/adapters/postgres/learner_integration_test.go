package postgres_test

import (
	"context"
	"errors"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/enrollment"
	"bot/internal/domain/learner"
	"bot/internal/ports"
)

func TestLearnerIdentityPostgres(t *testing.T) {
	ctx, tx := openBaseline(t)
	service := enrollment.New(postgres.NewLearners(tx, nil))

	for _, tt := range []struct {
		name     string
		id       learner.ID
		chat     int64
		prepare  func()
		wantErr  error
		wantChat int64
	}{
		{"регистрация", 21, -101, nil, nil, -101},
		{"существующий учащийся сохраняет чат", 21, -102, nil, nil, -101},
		{"заблокированный учащийся", 21, -103, func() {
			baselineExec(t, ctx, tx, "UPDATE users SET block = true WHERE tg_user_id = 21")
		}, enrollment.ErrBlocked, -101},
		{"старый опрос без чата", 21, 0, func() {
			baselineExec(t, ctx, tx, "UPDATE users SET block = false WHERE tg_user_id = 21")
		}, nil, -101},
		{"новый учащийся без чата", 44, 0, nil, enrollment.ErrChatRequired, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.prepare != nil {
				tt.prepare()
			}

			got, err := service.Identify(ctx, ports.Registration{ID: tt.id, ChatID: tt.chat, Name: "Учащийся"})
			if !errors.Is(err, tt.wantErr) || err == nil && got.ID() != tt.id {
				t.Fatalf("идентификатор %d, ошибка %v", got.ID(), err)
			}

			if tt.wantChat != 0 {
				var chat int64
				if err = tx.QueryRowContext(ctx, "SELECT chat_id FROM users WHERE tg_user_id = $1", tt.id).Scan(&chat); err != nil || chat != tt.wantChat {
					t.Fatalf("чат %d, ошибка %v", chat, err)
				}
			}
		})
	}

	t.Run("повторная запись не меняет блокировку и чат", func(t *testing.T) {
		baselineExec(t, ctx, tx, "UPDATE users SET block = true WHERE tg_user_id = 21")

		got, err := postgres.NewLearners(tx, nil).Register(context.Background(), ports.Registration{ID: 21, ChatID: -104})
		if err != nil || !got.Blocked() {
			t.Fatalf("блокировка %v, ошибка %v", got.Blocked(), err)
		}

		var chat int64
		if err = tx.QueryRowContext(ctx, "SELECT chat_id FROM users WHERE tg_user_id = 21").Scan(&chat); err != nil || chat != -101 {
			t.Fatalf("чат %d, ошибка %v", chat, err)
		}
	})
	t.Run("удалённый профиль требует чат для восстановления", func(t *testing.T) {
		baselineExec(t, ctx, tx, "INSERT INTO users (tg_user_id, chat_id, deleted_at) VALUES (42, -105, now())")

		if _, err := service.Identify(ctx, ports.Registration{ID: 42}); !errors.Is(err, enrollment.ErrChatRequired) {
			t.Fatalf("ошибка: %v", err)
		}

		if _, err := service.Identify(ctx, ports.Registration{ID: 42, ChatID: -106}); err != nil {
			t.Fatal(err)
		}

		var chat int64

		err := tx.QueryRowContext(ctx, "SELECT chat_id FROM users WHERE tg_user_id = 42 AND deleted_at IS NULL").Scan(&chat)
		if err != nil || chat != -106 {
			t.Fatalf("чат %d, ошибка %v", chat, err)
		}
	})
	t.Run("восстановление не снимает блокировку", func(t *testing.T) {
		baselineExec(t, ctx, tx, "UPDATE users SET deleted_at = now() WHERE tg_user_id = 21")

		_, err := service.Identify(ctx, ports.Registration{ID: 21, ChatID: -107})
		if !errors.Is(err, enrollment.ErrBlocked) {
			t.Fatalf("ошибка: %v", err)
		}
	})
}
