package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bot/internal/adapters/speech"
	"bot/internal/adapters/sqlite"
	"bot/internal/application/study"
	"bot/internal/config"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

func TestAudioReviewFlow(t *testing.T) {
	const answer = "The capital of Russia is Moscow."

	var synthesizer ports.SpeechSynthesizer = reviewSpeech(func(string) {})
	if os.Getenv("TG_BOT_TEST_PIPER") == "1" {
		synthesizer = speech.NewPiper(config.LoadSpeech())
	}

	for _, tt := range []struct {
		name      string
		scheduled bool
		reject    bool
		want      []string
	}{
		{"ручная выдача", false, false, []string{"sendRichMessage:1", "editMessageText:2", "editMessageText:1"}},
		{"выдача по расписанию", true, false, []string{"sendRichMessage:1", "editMessageText:2", "editMessageText:1"}},
		{"отказ Telegram", false, true, []string{"sendRichMessage:1", "sendMessage:0", "editMessageText:1", "editMessageText:0", "editMessageText:0"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "cards.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			_, err = db.ExecContext(ctx, `
				INSERT INTO users (tg_user_id, chat_id) VALUES (42,42);
				INSERT INTO tags (id, tag) VALUES (1,'eng');
				INSERT INTO questions (id, tag_id, question) VALUES (7,1,'Привет');
				INSERT INTO answers (question_id, answer, is_correct) VALUES (7,'The capital of Russia is Moscow.',true);
				INSERT INTO users_questions (question_id,user_id) VALUES (7,42);
			`)
			if err != nil {
				t.Fatal(err)
			}

			if err := sqlite.NewCatalogStore(db, nil).SetTagAudio(ctx, 42, 1, true); err != nil {
				t.Fatal(err)
			}

			var mu sync.Mutex
			var events []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()

				_, method, _ := strings.Cut(r.URL.Path, "/botlocal-test/")
				var fields map[string]string
				if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Error(err)
						return
					}

					fields = map[string]string{"rich_message": r.FormValue("rich_message"), "message_id": r.FormValue("message_id")}
					file, header, err := r.FormFile("rich0")
					if err != nil {
						t.Error(err)
					} else {
						defer file.Close()

						data, err := io.ReadAll(file)
						if err != nil || len(data) == 0 || header.Filename != "card.ogg" {
							t.Errorf("запись %d байт, имя %q, ошибка %v", len(data), header.Filename, err)
						}
					}
				} else if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
					t.Error(err)
					return
				}

				rich := fields["rich_message"]
				voices := strings.Count(rich, `"type":"voice_note"`) / 2
				switch voices {
				case 0:
					if rich != "" || (method != "sendMessage" && method != "editMessageText") {
						t.Errorf("неожиданный запрос %s", method)
					}
					events = append(events, method+":0")
				case 1, 2:
					if !strings.Contains(rich, "Привет") ||
						(method == "sendRichMessage" && strings.Contains(rich, answer)) ||
						(method == "editMessageText" && fields["message_id"] != "8") {
						t.Errorf("неверная карточка: %s %s", method, rich)
					}
					if voices == 2 && (!strings.Contains(rich, answer) || !strings.Contains(rich, "question-file")) {
						t.Errorf("при раскрытии потерян ответ или запись вопроса: %s", rich)
					}
					events = append(events, method+":"+string('0'+rune(voices)))
				default:
					t.Errorf("голосовых блоков %d", voices)
				}

				if tt.reject && rich != "" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"ok":false,"error_code":400,"description":"Bad Request: invalid media"}`)
					return
				}
				_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":8,"chat":{"id":42,"type":"private"}}}`)
			}))
			defer server.Close()

			bot, err := telebot.NewBot(telebot.Settings{Offline: true, Token: "local-test", URL: server.URL})
			if err != nil {
				t.Fatal(err)
			}

			observe := func(ctx context.Context, call func(context.Context) error) error { return call(ctx) }
			audio := study.NewCardAudio(synthesizer)
			store := sqlite.NewReviewStore(db, nil)
			reservations := sqlite.NewReservations(db, config.DefaultCacheTTL)
			service := study.NewReview(store, reservations, time.Now, func(int) int { return 0 })
			dispatch := study.NewDispatch(store, reservations, NewDelivery(bot, observe).WithCardAudio(audio, nil), time.Now)
			if tt.scheduled {
				err = dispatch.Run(ctx)
			} else {
				_, err = dispatch.SendDue(ctx, 42)
			}
			if err != nil {
				t.Fatal(err)
			}

			claim, err := reservations.Current(ctx, 42)
			if err != nil || claim.QuestionID != 7 {
				t.Fatalf("резерв: %+v, %v", claim, err)
			}

			message := &telebot.Message{ID: 8, Chat: &telebot.Chat{ID: 42, Type: telebot.ChatPrivate}}
			if !tt.reject {
				if err := json.Unmarshal([]byte(`{"blocks":[{"type":"voice_note","voice_note":{"file_id":"question-file"},"caption":{"text":"Озвучивание вопроса · синтетический голос"}}]}`), &message.RichMessage); err != nil {
					t.Fatal(err)
				}
			}

			callback := &telebot.Callback{ID: "show", Data: reviewData(7, claim.Owner),
				Sender: &telebot.User{ID: 42}, Message: message}
			c := bot.NewContext(telebot.Update{Callback: callback})
			review := NewReview(service, dispatch, observe).WithCardAudio(audio, nil)
			if err := review.View(true)(c); err != nil {
				t.Fatal(err)
			}

			if err := review.View(false)(c); err != nil {
				t.Fatal(err)
			}

			if _, err := service.Rate(ctx, 42, ports.Rating{QuestionID: 7, Correct: true, Owner: claim.Owner}); err != nil {
				t.Fatal(err)
			}

			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(events, tt.want) {
				t.Fatalf("последовательность Telegram: %v, ожидалась %v", events, tt.want)
			}
		})
	}
}
