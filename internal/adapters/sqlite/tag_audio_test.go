package sqlite_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bot/internal/adapters/sqlite"
	"bot/internal/domain/learner"
	"bot/internal/ports"
)

func TestSQLiteTagAudio(t *testing.T) {
	for _, tt := range []struct {
		name   string
		legacy bool
	}{
		{"новая база", false},
		{"обновление", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "cards.sqlite3")
			open := func() *sql.DB {
				t.Helper()

				db, err := sqlite.Open(ctx, path)
				if err != nil {
					t.Fatal(err)
				}

				t.Cleanup(func() { _ = db.Close() })

				return db
			}
			db := open()
			exec := func(statement string) {
				t.Helper()

				if _, err := db.ExecContext(ctx, statement); err != nil {
					t.Fatal(err)
				}
			}
			exec(`INSERT INTO users (tg_user_id, chat_id) VALUES (21,21),(22,22);
				INSERT INTO tags (id, tag) VALUES (1,'Общая тема'),(2,'Другая тема');
				INSERT INTO questions (id, tag_id, question) VALUES (7,1,'Вопрос'),(8,2,'Другой вопрос');
				INSERT INTO answers (question_id, answer, is_correct) VALUES (7,'Ответ',true),(8,'Ответ',true);
				INSERT INTO users_questions (question_id,user_id) VALUES (7,21),(7,22),(8,21);`)

			reopen := func() {
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}

				db = open()
			}

			if tt.legacy {
				exec("DROP TABLE learner_tag_audio; DELETE FROM goose_db_version WHERE version_id=3")
				reopen()
			}

			check := func(id learner.ID, tagID int64, want bool) {
				t.Helper()

				got, err := sqlite.NewCatalogStore(db, nil).TagAudio(ctx, id, tagID)
				if err != nil || got != want {
					t.Fatalf("учащийся %d, тег %d: %t, %v", id, tagID, got, err)
				}
			}
			check(21, 1, false)
			check(22, 1, false)

			for _, enabled := range []bool{false, true, true} {
				if err := sqlite.NewCatalogStore(db, nil).SetTagAudio(ctx, 21, 1, enabled); err != nil {
					t.Fatal(err)
				}

				check(21, 1, enabled)
			}

			reopen()
			check(21, 1, true)
			check(22, 1, false)
			check(21, 2, false)

			due, err := sqlite.NewReviewStore(db, nil).DueCard(ctx, 21, time.Now().Add(time.Hour), 8)
			if err != nil || due.ID != 7 || !due.AudioEnabled {
				t.Fatalf("карточка по расписанию: %+v, %v", due, err)
			}

			exec("UPDATE tags SET tag='Переименованная тема', is_pause=true WHERE id=1")
			check(21, 1, true)
			exec("UPDATE questions SET tag_id=2 WHERE id=7")

			moved, err := sqlite.NewReviewStore(db, nil).Card(ctx, 21, 7)
			if err != nil || moved.TagID != 2 || moved.AudioEnabled {
				t.Fatalf("карточка после переноса: %+v, %v", moved, err)
			}

			catalog := sqlite.NewCatalogStore(db, nil)
			if _, err := catalog.TagAudio(ctx, 21, 1); !errors.Is(err, ports.ErrMissing) {
				t.Fatalf("утраченный доступ: %v", err)
			}

			if err := catalog.SetTagAudio(ctx, 21, 1, false); !errors.Is(err, ports.ErrMissing) {
				t.Fatalf("изменение без доступа: %v", err)
			}

			exec("UPDATE questions SET tag_id=1 WHERE id=7")
			check(21, 1, true)

			for range 2 {
				if err := catalog.SetTagAudio(ctx, 21, 1, false); err != nil {
					t.Fatal(err)
				}
			}

			check(21, 1, false)
		})
	}
}
