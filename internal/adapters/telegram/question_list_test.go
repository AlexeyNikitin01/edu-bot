package telegram

import (
	"strings"
	"testing"
)

func TestQuestionListText(t *testing.T) {
	first := strings.Repeat("Long text ", 280) + "<end>"
	message := questionListText("Questions", []string{first, "Short question"})
	if !strings.Contains(message, "&lt;end&gt;") || !strings.Contains(message, "<b>2.</b> Short question") {
		t.Fatal("the long question should use room left by the shorter question")
	}

	filled := questionListText("Questions", []string{strings.Repeat("😀", 2000), strings.Repeat("x", 4000)})
	if messageLength(filled) > 4000 || strings.Count(filled, "…") != 2 {
		t.Fatal("oversized questions should fit within the message budget")
	}
}
