package telegram

import (
	"context"
	"fmt"
	"testing"

	"bot/internal/ports"

	"gopkg.in/telebot.v3"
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

	card := ports.Card{ID: 21, Text: "текст", Answer: "ответ"}
	if reviewText(card, false) != ": текст" || reviewText(card, true) != ": текст\n\nответ" {
		t.Fatal("видимость ответа нарушена")
	}

	for _, row := range reviewButtons(card, "token", false).InlineKeyboard {
		for _, button := range row {
			if button.Data != "21:token" {
				t.Fatalf("потерян резерв в кнопке: %+v", button)
			}
		}
	}
}
