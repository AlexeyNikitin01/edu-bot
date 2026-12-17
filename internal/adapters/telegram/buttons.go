package telegram

import "gopkg.in/telebot.v4"

const deleteIcon = "🗑️"
const searchIcon = "🔎"

func navigationRow(buttons ...telebot.Btn) telebot.Row {
	var row telebot.Row
	for _, button := range buttons {
		if button.Unique != "" {
			row = append(row, button)
		}
	}
	return row
}

func repeatIcon(active bool) string {
	if active {
		return "⏸️"
	}
	return "▶️"
}

func listTitleButton(text, action, data string, index int) telebot.Btn {
	button := telebot.Btn{Text: text, Unique: action, Data: data, Style: telebot.ButtonStyleSuccess}
	if index%2 == 0 {
		button.Style = telebot.ButtonStylePrimary
	}

	return button
}
