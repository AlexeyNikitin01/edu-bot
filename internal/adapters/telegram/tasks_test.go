package telegram

import (
	"testing"

	"bot/internal/adapters/telegram/task"
	"bot/internal/ports"
)

func TestPracticeButtonsKeepQuestionAndTopicKeys(t *testing.T) {
	card := ports.Card{ID: 21, TagID: 4, Active: true}
	for _, tt := range []struct {
		show     bool
		expected string
	}{
		{false, task.INLINE_SHOW_ANSWER_TASK}, {true, task.INLINE_TURN_ANSWER_TASK},
	} {
		buttons := taskButtons(card, tt.show).InlineKeyboard
		if buttons[0][0].Unique != tt.expected || buttons[1][1].Unique != task.INLINE_SKIP_TASK || buttons[1][1].Data != "21" {
			t.Fatalf("кнопки задачи: %+v", buttons)
		}
	}

	next := taskNavigation(card).InlineKeyboard[0][0]
	if next.Unique != PracticeTopic || next.Data != "4" {
		t.Fatalf("переход к теме: %+v", next)
	}
}
