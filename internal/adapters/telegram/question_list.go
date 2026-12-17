package telegram

import (
	"fmt"
	"html"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func questionListText(heading string, questions []string) string {
	if len(questions) == 0 {
		return heading
	}

	lengths := make([]int, len(questions))
	for i, question := range questions {
		lengths[i] = messageLength(question)
	}
	slices.Sort(lengths)

	// Reserve room for the heading, numbers, and spacing under Telegram's 4096-character limit.
	remaining := max(0, 4000-messageLength(heading)-16*len(questions))
	limit := 0
	for i, length := range lengths {
		limit = min(length, remaining/(len(lengths)-i))
		if limit < length {
			break
		}
		remaining -= length
	}

	var message strings.Builder
	message.WriteString(heading)
	for i, question := range questions {
		fmt.Fprintf(&message, "\n\n<b>%d.</b> %s", i+1, html.EscapeString(messageExcerpt(question, limit)))
	}
	return message.String()
}

func messageLength(text string) int {
	length := 0
	for _, r := range text {
		length += utf16.RuneLen(r)
	}
	return length
}

func messageExcerpt(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	for offset, r := range text {
		width := utf16.RuneLen(r)
		if width > limit || width == limit && offset+utf8.RuneLen(r) < len(text) {
			return text[:offset] + "…"
		}
		limit -= width
	}
	return text
}
