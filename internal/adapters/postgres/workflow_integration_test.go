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
	"gopkg.in/telebot.v4"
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
	catalogUI := telegram.NewCatalog(catalogService, nil, signals.For(telemetry.CreateQuestion))
	tagsPort := signals.WrapCRUD(postgres.NewTagCRUD(conn), telemetry.CRUDTag)
	management := catalog.NewManagement(catalogStore, catalogStore, catalogService).WithTagUpdater(tagsPort)
	catalogUI.WithManagement(management, signals.For(telemetry.ManageCatalog))
	reservation := drafts.NewReservations(client, time.Minute, signals.For(telemetry.ReviewRedis))
	reviewStore := postgres.NewReviewStore(conn, signals.For(telemetry.ReviewPostgres))
	review := study.NewReview(reviewStore, reservation, time.Now, func(n int) int { return n / 2 })
	dispatch := study.NewDispatch(reviewStore, reservation, telegram.NewDelivery(bot, signals.For(telemetry.SendQuestion)), time.Now)
	practice := study.NewPractice(postgres.NewPracticeStore(conn, signals.For(telemetry.PracticePostgres)), review)
	identity := enrollment.New(postgres.NewLearners(conn, signals.For(telemetry.PostgresLearner)))
	telegram.ConfigureBot(ctx, bot, telegram.Identity(ctx, identity, signals.For(telemetry.Identify)), catalogUI, telegram.NewReview(review, dispatch, signals.For(telemetry.ReviewQuestion)), telegram.NewTasks(practice, signals.For(telemetry.PracticeTask)))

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
	press := func(label string) {
		t.Helper()
		wire := api.callback(label)
		action, data, ok := strings.Cut(strings.TrimPrefix(wire, "\f"), "|")
		if !ok {
			t.Fatalf("кнопка %q отсутствует в списке", label)
		}
		button(action, data)
	}
	requireText := func(text string) {
		t.Helper()

		if !strings.Contains(api.lastText(), text) {
			t.Fatalf("ожидалось сообщение %q, получено %q", text, api.lastText())
		}
	}
	openEdit := func(questionID int64, title string, compactRow bool) {
		t.Helper()

		wire := fmt.Sprint(questionID)
		if !api.hasEditButton(wire, title, compactRow) {
			t.Fatalf("неверное расположение кнопки редактирования вопроса %d для %q", questionID, title)
		}
		button(question.INLINE_EDIT_QUESTION, wire)
		requireText("Редактирование карточки")
	}

	message("/start")
	requireText("Повторение и практика")
	message(menu.BTN_NEXT_QUESTION)
	requireText("Повторять пока нечего")
	message(menu.BTN_ADD_QUESTION)
	message("Go")
	message(strings.Repeat("я", 1001))
	requireText("1000 символов")
	message("Ручная карточка")
	message("Ручной ответ")
	requireText(question.MSG_SUCCESS)
	message(menu.BTN_ADD_QUESTION)
	message("/cancel")
	requireText(question.MSG_CANCEL)
	message("Вопрос;Go;Ответ")
	requireText("Не удалось распознать")
	addCard := func(tag, title, answer string) {
		message(menu.BTN_ADD_QUESTION)
		message(tag)
		message(title)
		message(answer)
		requireText(question.MSG_SUCCESS)
	}
	addCard("Go", "Импортированная карточка", "Исходный ответ")
	addCard("Практика", "ЗАДАЧА: одна", "Первое решение")
	addCard("Практика", "ЗАДАЧА: две", "Второе решение")
	addCard("Алгоритмы", "ЗАДАЧА: три", "Третье решение")
	message(menu.BTN_ADD_QUESTION)
	if !api.hasAlternatingTitles(telegram.SelectTagID, 2) {
		t.Fatal("цвета тегов при создании вопроса не чередуются")
	}
	message("/cancel")
	message(menu.BTN_MANAGMENT_QUESTION)
	requireText("Мои вопросы")
	if !api.hasAlternatingTitles(tags.INLINE_BTN_QUESTION_BY_TAG, 2) {
		t.Fatal("цвета тегов в каталоге не чередуются")
	}
	if api.callback("Алгоритмы") == "" || api.callback("Go") != "" {
		t.Fatal("каталог не показал два самых новых тега")
	}

	message(menu.BTN_SEARCH)
	press("🔎")
	message("алгоримты")
	requireText("Найдено: 1")
	if api.callback("Алгоритмы") == "" {
		t.Fatal("поиск тега не учёл перестановку букв")
	}
	press("Задачи")
	requireText("Найдено: 1")
	if api.callback("ЗАДАЧА: три") == "" {
		t.Fatal("поиск задачи не учёл название тега")
	}
	press("Сбросить")
	requireText("Найдено: 3")
	if api.callback("ЗАДАЧА: одна") != "" {
		t.Fatal("на первой странице больше двух задач")
	}
	press("Дальше →")
	if api.callback("ЗАДАЧА: одна") == "" {
		t.Fatal("третья задача не появилась на второй странице")
	}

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
	exec("UPDATE questions SET created_at=now()-INTERVAL '10 days' WHERE question='Ручная карточка'")
	exec("UPDATE users_questions SET is_pause=true WHERE question_id=(SELECT id FROM questions WHERE question='Ручная карточка')")
	message(menu.BTN_SEARCH)
	press("Вопросы")
	requireText("Найдено: 2")
	press("Дата: любая")
	requireText("Найдено: 1")
	press("Все статусы")
	press("Активные")
	requireText("Ничего не найдено")
	press("Дата: 7 дн.")
	requireText("Найдено: 1")
	if !strings.Contains(api.lastText(), "Ручная карточка") {
		t.Fatal("фильтр паузы и даты не оставил старый вопрос на паузе")
	}
	exec("UPDATE users_questions SET is_pause=false WHERE question_id=(SELECT id FROM questions WHERE question='Ручная карточка')")

	message("/search ручная каротчка")
	requireText("Найдено: 1")
	if !strings.Contains(api.lastText(), "Ручная карточка") {
		t.Fatal("команда /search не нашла вопрос с опечаткой")
	}
	press("⏸️")
	requireText("Найдено: 1")
	press("▶️")
	if api.callback("⏸️") == "" {
		t.Fatal("поиск не обновил значок после возобновления вопроса")
	}

	button(tags.INLINE_BTN_QUESTION_BY_TAG, "Go_page_1")
	requireText("Go")
	if !api.hasAlternatingTitles(question.INLINE_EDIT_QUESTION, 2) {
		t.Fatal("цвета названий вопросов не чередуются")
	}

	var questionID, answerID int64
	if err = conn.QueryRowContext(ctx, "SELECT q.id,a.id FROM questions q JOIN answers a ON a.question_id=q.id WHERE q.question='Импортированная карточка'").Scan(&questionID, &answerID); err != nil {
		t.Fatal(err)
	}

	openEdit(questionID, "Импортированная карточка", true)
	button(question.INLINE_EDIT_NAME_QUESTION, fmt.Sprint(questionID))
	message(strings.Repeat("я", 1001))
	requireText("1000 символов")
	message("Импортированная карточка")
	requireText(question.MSG_SUCCESS_UPDATE_NAME_QUESTION)
	button(question.INLINE_EDIT_ANSWER_QUESTION, fmt.Sprint(answerID))
	requireText("Отправьте новое значение")
	message("Исправленный ответ")
	requireText(question.MSG_SUCCESS_UPDATE_ANSWER)
	button(question.INLINE_SHOW_ANSWER, fmt.Sprintf("%d_0_Go", questionID))
	requireText("Исправленный ответ")
	exec(fmt.Sprintf("UPDATE users_questions SET time_repeat=now()+INTERVAL '30 minutes' WHERE user_id=%d", userID))
	message(menu.BTN_SEARCH)
	press("Вопросы")
	press("Срок: любой")
	requireText("Ничего не найдено")
	press("Готовые")
	requireText("Найдено: 2")
	message(menu.BTN_NEXT_QUESTION)
	requireText("Следующий вопрос будет через")
	exec(fmt.Sprintf("UPDATE users_questions SET time_repeat=now()-INTERVAL '1 hour' WHERE question_id=%d", questionID))
	message(menu.BTN_NEXT_QUESTION)

	requireText("Импортированная карточка")
	requireText("Показов: 1 · Верно: 0 · Неверно: 0")

	if !api.hasRatingStyles() {
		t.Fatal("в карточке повторения не переданы цвета кнопок оценки")
	}
	if strings.Contains(api.lastText(), "Исправленный") {
		t.Fatal("ответ виден до раскрытия")
	}
	openEdit(questionID, question.BtnShowAnswer, false)

	claim, err := reservation.Current(ctx, userID)
	if err != nil || claim.QuestionID != questionID {
		t.Fatalf("резерв %+v, ошибка %v", claim, err)
	}

	message(menu.BTN_NEXT_QUESTION)
	requireText("Импортированная карточка")
	requireText("Показов: 2 · Верно: 0 · Неверно: 0")
	resent, err := reservation.Current(ctx, userID)
	if err != nil || resent.QuestionID != questionID || resent.Owner == "" || resent.Owner == claim.Owner {
		t.Fatalf("резерв повторно отправленной карточки %+v, ошибка %v", resent, err)
	}

	exec(fmt.Sprintf("UPDATE users_questions SET time_repeat=now()-INTERVAL '1 hour' WHERE user_id=%d AND question_id<>%d", userID, questionID))
	message(menu.BTN_NEXT_QUESTION)
	requireText("Ручная карточка")
	next, err := reservation.Current(ctx, userID)
	if err != nil || next.QuestionID == questionID || next.Owner == "" {
		t.Fatalf("резерв следующей карточки %+v, ошибка %v", next, err)
	}

	button(question.INLINE_REMEMBER_HIGH_QUESTION, fmt.Sprintf("%d:%s", questionID, resent.Owner))
	current, err := reservation.Current(ctx, userID)
	if err != nil || current != next {
		t.Fatalf("оценка старой карточки поменяла текущий резерв на %+v, ошибка %v", current, err)
	}

	button(question.INLINE_REMEMBER_HIGH_QUESTION, fmt.Sprintf("%d:%s", next.QuestionID, next.Owner))
	requireText("Импортированная карточка")
	openEdit(questionID, question.BtnShowAnswer, false)
	claim, err = reservation.Current(ctx, userID)
	if err != nil || claim.QuestionID != questionID || claim.Owner == "" {
		t.Fatalf("резерв после оценки %+v, ошибка %v", claim, err)
	}
	button(question.INLINE_REMEMBER_HIGH_QUESTION, fmt.Sprintf("%d:%s", questionID, claim.Owner))

	var correctly int
	if err = conn.QueryRowContext(ctx, "SELECT total_correct FROM users_questions WHERE question_id=$1", questionID).Scan(&correctly); err != nil || correctly != 1 {
		t.Fatalf("оценка %d, ошибка %v", correctly, err)
	}

	message(menu.BTN_SEARCH)
	press("Теги задач")
	press("Практика")
	requireText("Найдено: 2")

	message(menu.BTN_NEXT_TASK)
	requireText("Теги задач")
	if !api.hasAlternatingTitles(telegram.PracticeTopic, 2) || api.callback("Алгоритмы") == "" || api.callback("Практика") == "" {
		t.Fatal("цвета тегов задач не чередуются")
	}
	press("🔎")
	message("практика")
	requireText("Найдено: 1")
	press("Практика")
	requireText("ЗАДАЧА")
	if text := api.lastText(); !strings.Contains(text, "ЗАДАЧА: одна") && !strings.Contains(text, "ЗАДАЧА: две") {
		t.Fatalf("выбрана задача из другого тега: %q", text)
	}
	if !api.hasRatingStyles() {
		t.Fatal("в карточке практики не переданы цвета кнопок оценки")
	}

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

	button(tags.INLINE_BTN_QUESTION_BY_TAG, "Go_page_1")
	press("🗑️")

	if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM questions WHERE id=$1 AND deleted_at IS NULL", questionID).Scan(&correctly); err != nil || correctly != 0 {
		t.Fatalf("удаление: %d %v", correctly, err)
	}

	message("/search ручная каротчка")
	requireText("Найдено: 1")
	press("🗑️")
	requireText("Ничего не найдено")

	for i := 1; i <= 9; i++ {
		title := fmt.Sprintf("Карточка навигации %d", i)
		if i == 9 {
			title += strings.Repeat(" длинный текст", 55) + " <конец вопроса>"
		}
		addCard("Навигация", title, "Ответ")
	}
	checkQuestionPagination := func(withTags bool) {
		t.Helper()
		requireText("Страница 1 из 3")
		requireText("&lt;конец вопроса&gt;")
		if !api.hasAlternatingTitles(question.INLINE_EDIT_QUESTION, 3) ||
			api.callback("Вопрос 3") == "" || strings.Contains(api.lastText(), "Карточка навигации 6") {
			t.Fatal("первая страница должна показывать три новых вопроса")
		}
		press("Дальше →")
		requireText("Страница 2 из 3")
		if !api.hasNavigationRow(withTags) {
			t.Fatal("кнопки «Назад», «🔎» и «Дальше» должны стоять в одном ряду")
		}
		press("← Назад")
		requireText("Страница 1 из 3")
	}
	message(menu.BTN_MANAGMENT_QUESTION)
	press("Навигация")
	checkQuestionPagination(true)
	message("/search карточка навигации")
	checkQuestionPagination(false)

	recorder := httptest.NewRecorder()
	signals.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	metrics := recorder.Body.String()
	for _, name := range []string{"catalog.create", "catalog.manage", "study.review", "study.practice", "telegram.delivery", "redis.draft.put", "postgres.tag.update"} {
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
	mu       sync.Mutex
	text     string
	keyboard [][]telebot.InlineButton
}

func (a *workflowTelegram) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)

	var request map[string]any

	_ = json.Unmarshal(data, &request)
	if text, ok := request["text"].(string); ok {
		var markup telebot.ReplyMarkup
		if raw, ok := request["reply_markup"].(string); ok {
			_ = json.Unmarshal([]byte(raw), &markup)
		}
		a.mu.Lock()
		a.text = text
		a.keyboard = markup.InlineKeyboard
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

func (a *workflowTelegram) callback(label string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, row := range a.keyboard {
		for _, button := range row {
			if button.Text == label {
				return button.Data
			}
		}
	}
	return ""
}

func (a *workflowTelegram) hasNavigationRow(withTags bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, row := range a.keyboard {
		if withTags {
			if len(row) != 4 || row[0].Text != question.MSG_BACK_TAGS {
				continue
			}
			row = row[1:]
		}
		if len(row) == 3 && row[0].Text == "← Назад" && row[1].Text == "🔎" && row[2].Text == "Дальше →" {
			return true
		}
	}
	return false
}

func (a *workflowTelegram) hasRatingStyles() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	for _, row := range a.keyboard {
		if len(row) == 2 && row[0].Text == question.MSG_REMEMBER && row[1].Text == question.MSG_FORGOT {
			return row[0].Style == telebot.ButtonStyleSuccess && row[1].Style == telebot.ButtonStyleDanger
		}
	}
	return false
}

func (a *workflowTelegram) hasAlternatingTitles(action string, count int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	styles := []telebot.ButtonStyle{telebot.ButtonStylePrimary, telebot.ButtonStyleSuccess}
	position := 0
	for _, row := range a.keyboard {
		for _, button := range row {
			if strings.HasPrefix(button.Data, "\f"+action+"|") {
				if action == "browse" && !strings.Contains(button.Data, ":t=") {
					continue
				}
				if button.Style != styles[position%len(styles)] {
					return false
				}
				position++
			}
		}
	}
	return position == count
}

func (a *workflowTelegram) hasEditButton(wire, title string, compactRow bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	editCallback := "\f" + question.INLINE_EDIT_QUESTION + "|" + wire

	for _, row := range a.keyboard {
		if len(row) == 0 {
			continue
		}
		if compactRow && len(row) == 3 && row[0].Data == editCallback &&
			strings.HasPrefix(row[0].Text, "Вопрос ") && strings.Contains(a.text, title) &&
			(row[1].Text == "⏸️" || row[1].Text == "▶️") && row[2].Text == "🗑️" {
			return true
		}
		if !compactRow && len(row) == 2 && row[0].Text == title && row[1].Text == question.BtnEdit && row[1].Data == editCallback {
			return true
		}
	}
	return false
}
