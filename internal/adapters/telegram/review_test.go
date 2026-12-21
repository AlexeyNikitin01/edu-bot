package telegram

import (
	"context"

	"fmt"

	"testing"

	"bot/internal/adapters/telegram/question"

	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

func TestReviewTransport(t *testing.T) {
	for _, tt := range []struct {
		data  string
		id    int64
		owner string
	}{
		{"21", 21, ""}, {"21:token", 21, "token"}, {"21:", 21, ""},
	} {
		id, owner, err := decodeReviewData(tt.data)
		if err != nil || id != tt.id || owner != tt.owner {
			t.Fatalf("%s: %d %q %v", tt.data, id, owner, err)
		}
	}

	for _, tt := range []struct {
		err  error
		want ports.SendOutcome
	}{
		{nil, ports.Sent}, {fmt.Errorf("ответ: %w", telebot.ErrBadUserID), ports.Rejected},
		{telebot.ErrInternal, ports.Unknown}, {context.DeadlineExceeded, ports.Unknown},
	} {
		if got := deliveryOutcome(tt.err); got != tt.want {
			t.Fatalf("исход %v вместо %v: %v", got, tt.want, tt.err)
		}
	}

	card := ports.Card{ID: 21, Tag: "Go & SQL", Text: "x < y", Answer: "<ответ>"}
	preview := "<b>🔁 Вопрос</b>\n<i>Go &amp; SQL</i>\n\nx &lt; y"
	stats := "\n\n<b>Статистика</b>\nПоказов: 0 · Верно: 0 · Неверно: 0"
	if reviewText(card, false) != preview+stats || reviewText(card, true) != preview+"\n\n<b>Ответ</b>\n<blockquote>&lt;ответ&gt;</blockquote>"+stats {
		t.Fatal("видимость ответа нарушена")
	}

	for _, show := range []bool{false, true} {
		rows := reviewButtons(card, "token", show).InlineKeyboard
		if edit := rows[0][1]; edit.Unique != question.INLINE_EDIT_QUESTION || edit.Data != "21" {
			t.Fatalf("кнопка редактирования вопроса: %+v", edit)
		}
		for _, row := range rows {
			for _, button := range row {
				if button.Unique != question.INLINE_EDIT_QUESTION && button.Data != "21:token" {
					t.Fatalf("потерян резерв в кнопке: %+v", button)
				}
			}
		}
	}
}

type reviewAudioContext struct {
	telebot.Context
	cb      *telebot.Callback
	editErr error
	edited  string
}

func (c *reviewAudioContext) Callback() *telebot.Callback { return c.cb }
func (c *reviewAudioContext) Sender() *telebot.User       { return c.cb.Sender }
func (c *reviewAudioContext) Data() string                { return "7:owner" }
func (c *reviewAudioContext) Get(string) any              { return nil }
func (c *reviewAudioContext) Respond(...*telebot.CallbackResponse) error {
	return nil
}
func (c *reviewAudioContext) Edit(value interface{}, _ ...interface{}) error {
	c.edited, _ = value.(string)
	return c.editErr
}

type reviewSpeech func(string)

func (s reviewSpeech) Synthesize(_ context.Context, text string) ([]byte, error) {
	s(text)
	return []byte("voice"), nil
}
