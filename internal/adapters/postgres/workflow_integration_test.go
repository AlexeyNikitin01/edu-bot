package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"bot/internal/adapters/postgres"
	drafts "bot/internal/adapters/redis"
	"bot/internal/adapters/telegram"
	"bot/internal/adapters/telegram/menu"
	"bot/internal/adapters/telegram/question"
	"bot/internal/adapters/telegram/tags"
	"bot/internal/adapters/telegram/task"
	"bot/internal/adapters/telemetry"
	"bot/internal/application/catalog"
	"bot/internal/application/enrollment"
	"bot/internal/application/study"
	"bot/internal/domain/learner"

	redisclient "github.com/redis/go-redis/v9"
	"gopkg.in/telebot.v3"
)

func TestLearningWorkflow(t *testing.T) {
	addr := os.Getenv("TG_BOT_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("укажите TG_BOT_TEST_REDIS_ADDR")
	}

	ctx, _, conn, _, exec := openCommitted(t)
	userID := learner.ID(time.Now().UnixNano() / 1000)
	client := redisclient.NewClient(&redisclient.Options{Addr: addr})

	t.Cleanup(func() {
		_ = client.Del(context.Background(), fmt.Sprintf("user:%d:draft", userID), fmt.Sprintf("user:%d:waiting", userID), fmt.Sprintf("user:%d:waiting:owner", userID)).Err()
		_ = client.Close()
	})

	api := &workflowTelegram{}

	server := httptest.NewServer(http.HandlerFunc(api.serve))
	defer server.Close()

	bot, err := telebot.NewBot(telebot.Settings{Offline: true, URL: server.URL, Token: "test", Synchronous: true, OnError: func(err error, _ telebot.Context) { t.Error(err) }})
	if err != nil {
		t.Fatal(err)
	}

	signals, err := telemetry.Start(ctx, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer signals.Close(context.Background())

	draftsPort := signals.WrapCRUD(drafts.NewDraftRepository(client, time.Minute), telemetry.CRUDDraft)
	catalogService := catalog.NewCreation(drafts.NewCRUDDrafts(draftsPort), postgres.NewQuestionWriter(conn, signals.For(telemetry.PostgresQuestion)), time.Now)
	catalogStore := postgres.NewCatalogStore(conn, signals.For(telemetry.PostgresCatalog))
	catalogUI := telegram.NewCatalog(catalogService, nil, signals.For(telemetry.CreateQuestion), signals.For(telemetry.ImportQuestions))
	tagsPort := signals.WrapCRUD(postgres.NewTagCRUD(conn), telemetry.CRUDTag)
	management := catalog.NewManagement(catalogStore, catalogStore, catalogService).WithTagUpdater(tagsPort)
	catalogUI.WithManagement(management, signals.For(telemetry.ManageCatalog))
	reservation := drafts.NewReservations(client, time.Minute, signals.For(telemetry.ReviewRedis))
	reviewStore := postgres.NewReviewStore(conn, signals.For(telemetry.ReviewPostgres))
	review := study.NewReview(reviewStore, reservation, time.Now, func(n int) int { return n / 2 })
	practice := study.NewPractice(postgres.NewPracticeStore(conn, signals.For(telemetry.PracticePostgres)), review)
	identity := enrollment.New(postgres.NewLearners(conn, signals.For(telemetry.PostgresLearner)))
	telegram.ConfigureBot(ctx, bot, telegram.Identity(ctx, identity, signals.For(telemetry.Identify)), catalogUI, telegram.NewReview(review, signals.For(telemetry.ReviewQuestion)), telegram.NewTasks(practice, signals.For(telemetry.PracticeTask)))

	var updateID int

	user := &telebot.User{ID: int64(userID), FirstName: "Учащийся"}
	message := func(text string) {
		updateID++
		bot.ProcessUpdate(telebot.Update{ID: updateID, Message: &telebot.Message{ID: updateID, Sender: user, Chat: &telebot.Chat{ID: user.ID, Type: telebot.ChatPrivate}, Text: text}})
	}
	button := func(unique, data string) {
		updateID++
		bot.ProcessUpdate(telebot.Update{ID: updateID, Callback: &telebot.Callback{ID: fmt.Sprint(updateID), Sender: user,
			Message: &telebot.Message{ID: updateID, Sender: user, Chat: &telebot.Chat{ID: user.ID, Type: telebot.ChatPrivate}},
			Data:    "\f" + unique + "|" + data}})
	}
	requireText := func(text string) {
		t.Helper()

		if !strings.Contains(api.lastText(), text) {
			t.Fatalf("ожидалось сообщение %q, получено %q", text, api.lastText())
		}
	}

	message("/start")
	requireText("Добро пожаловать")
	message(menu.BTN_ADD_QUESTION)
	message("Go")
	message("Ручная карточка")
	message("Ручной ответ")
	requireText(question.MSG_SUCCESS)
	message(menu.BTN_ADD_QUESTION)
	message("/cancel")
	requireText(question.MSG_CANCEL)
	message("Импортированная карточка;Go;Импортированный ответ\nПустой;Go;")
	requireText("Ошибок: 1")
	message("ЗАДАЧА: одна;Практика;Первое решение\nЗАДАЧА: две;Практика;Второе решение")
	requireText("Успешно добавлено: 2")
	message(menu.BTN_MANAGMENT_QUESTION)
	requireText("Список тегов")

	var tagID int64
	if err = conn.QueryRowContext(ctx, "SELECT id FROM tags WHERE tag='Go'").Scan(&tagID); err != nil {
		t.Fatal(err)
	}

	for _, want := range []bool{true, false} {
		button(tags.INLINE_PAUSE_TAG, fmt.Sprintf("%d:0", tagID))

		var paused bool
		if err = conn.QueryRowContext(ctx, "SELECT is_pause FROM tags WHERE id=$1", tagID).Scan(&paused); err != nil || paused != want {
			t.Fatalf("пауза тега: %v, ошибка %v", paused, err)
		}
	}

	button(tags.INLINE_BTN_QUESTION_BY_TAG, "Go_page_1")
	requireText("Go")

	var questionID, answerID int64
	if err = conn.QueryRowContext(ctx, "SELECT q.id,a.id FROM questions q JOIN answers a ON a.question_id=q.id WHERE q.question='Импортированная карточка'").Scan(&questionID, &answerID); err != nil {
		t.Fatal(err)
	}

	button(question.INLINE_EDIT_ANSWER_QUESTION, fmt.Sprint(answerID))
	requireText("Введите новое значение")
	message("Исправленный ответ")
	requireText(question.MSG_SUCCESS_UPDATE_ANSWER)
	button(question.INLINE_SHOW_ANSWER, fmt.Sprintf("%d_0_Go", questionID))
	requireText("Исправленный ответ")
	exec(fmt.Sprintf("UPDATE users_questions SET time_repeat=now()-INTERVAL '1 hour' WHERE question_id=%d", questionID))

	dispatch := study.NewDispatch(reviewStore, reservation, telegram.NewDelivery(bot, signals.For(telemetry.SendQuestion)), time.Now)
	if err = dispatch.Run(ctx); err != nil {
		t.Fatal(err)
	}

	requireText("Импортированная карточка")

	if strings.Contains(api.lastText(), "Исправленный") {
		t.Fatal("ответ виден до раскрытия")
	}

	claim, err := reservation.Current(ctx, userID)
	if err != nil || claim.QuestionID != questionID {
		t.Fatalf("резерв %+v, ошибка %v", claim, err)
	}

	button(question.INLINE_REMEMBER_HIGH_QUESTION, fmt.Sprintf("%d:%s", questionID, claim.Owner))

	var correctly int
	if err = conn.QueryRowContext(ctx, "SELECT total_correct FROM users_questions WHERE question_id=$1", questionID).Scan(&correctly); err != nil || correctly != 1 {
		t.Fatalf("оценка %d, ошибка %v", correctly, err)
	}

	message(menu.BTN_NEXT_TASK)
	requireText("Список тегов")
	button(question.INLINE_BTN_TASK_BY_TAG, "Практика")
	requireText("ЗАДАЧА")

	first := api.lastText()

	var taskID int64

	title := "ЗАДАЧА: одна"
	if strings.Contains(first, "две") {
		title = "ЗАДАЧА: две"
	}

	if err = conn.QueryRowContext(ctx, "SELECT id FROM questions WHERE question=$1", title).Scan(&taskID); err != nil {
		t.Fatal(err)
	}

	button(task.INLINE_SKIP_TASK, fmt.Sprint(taskID))
	requireText("ЗАДАЧА")

	if api.lastText() == first {
		t.Fatal("пропуск вернул ту же задачу")
	}

	button(question.INLINE_BTN_DELETE_QUESTION, fmt.Sprintf("%d_0_Go", questionID))

	if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM questions WHERE id=$1 AND deleted_at IS NULL", questionID).Scan(&correctly); err != nil || correctly != 0 {
		t.Fatalf("удаление: %d %v", correctly, err)
	}

	recorder := httptest.NewRecorder()
	signals.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	metrics := recorder.Body.String()
	for _, name := range []string{"catalog.create", "catalog.import", "catalog.manage", "study.review", "study.practice", "telegram.delivery", "redis.draft.put", "postgres.tag.update"} {
		if !strings.Contains(metrics, name) {
			t.Errorf("нет метрики %s", name)
		}
	}

	if !strings.Contains(metrics, `tg_bot_operations_total{operation="postgres.tag.update",outcome="success"} 2`) {
		t.Fatal("два переключения тега должны учитываться по одному разу")
	}

	if strings.Contains(metrics, "Импортированная карточка") || strings.Contains(metrics, "Исправленный ответ") {
		t.Fatal("пользовательский текст попал в метрики")
	}

	if path := os.Getenv("TG_BOT_TEST_METRICS_FILE"); path != "" {
		if err = os.WriteFile(path, []byte(metrics), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

type workflowTelegram struct {
	mu   sync.Mutex
	text string
}

func (a *workflowTelegram) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)

	var request map[string]any

	_ = json.Unmarshal(data, &request)
	if text, ok := request["text"].(string); ok {
		a.mu.Lock()
		a.text = text
		a.mu.Unlock()
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}}`)
}

func (a *workflowTelegram) lastText() string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.text
}
