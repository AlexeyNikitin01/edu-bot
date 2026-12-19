package redis

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"

	redisclient "github.com/redis/go-redis/v9"
)

// legacyQuestionDraft представляет черновик вопроса для создания или редактирования
type legacyQuestionDraft struct {
	Step             int      // Текущий шаг в процессе создания
	Question         string   // Текст вопроса
	Tag              string   // Тег вопроса
	Answers          []string // Список ответов
	TagID            int64    // ID тега для редактирования
	QuestionIDByTag  int64    // ID вопроса для изменения тега
	QuestionIDByName int64    // ID вопроса для изменения названия
	AnswerID         int64    // ID ответа для редактирования
}

func TestLegacyDraftRoundTrip(t *testing.T) {
	addr := os.Getenv("TG_BOT_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("укажите TG_BOT_TEST_REDIS_ADDR для тестового Redis")
	}

	client := redisclient.NewClient(&redisclient.Options{Addr: addr})

	t.Cleanup(func() { _ = client.Close() })
	ctx := t.Context()
	id := learner.ID(time.Now().UnixNano())
	key := draftKey(id)

	t.Cleanup(func() { _ = client.Del(context.Background(), key).Err() })

	legacy := legacyQuestionDraft{Step: 2, Tag: "Go", QuestionIDByName: 13}

	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}

	if err = client.Set(ctx, key, data, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}

	drafts := NewDrafts(client, 2*time.Minute, nil)

	d, exists, err := drafts.Get(ctx, id)
	if err != nil || !exists || d.Step != ports.TitleStep || !d.Editing() || d.QuestionIDByName != 13 {
		t.Fatalf("старый черновик: %+v, ошибка %v", d, err)
	}

	d.Question = "Вопрос"
	if err = drafts.Put(ctx, id, d); err != nil {
		t.Fatal(err)
	}

	if ttl := client.TTL(ctx, key).Val(); ttl < 110*time.Second || ttl > 2*time.Minute {
		t.Fatalf("срок жизни: %s", ttl)
	}

	if err = json.Unmarshal([]byte(client.Get(ctx, key).Val()), &legacy); err != nil || legacy.Question != "Вопрос" || legacy.QuestionIDByName != 13 {
		t.Fatalf("новый формат несовместим: %+v %v", legacy, err)
	}

	if err = drafts.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}

	if _, exists, err = drafts.Get(ctx, id); exists || err != nil {
		t.Fatalf("черновик остался: %v", err)
	}
}
