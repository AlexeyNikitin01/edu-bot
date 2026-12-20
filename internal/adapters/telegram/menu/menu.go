package menu

import (
	"gopkg.in/telebot.v4"
)

const StudyReminders = "🔔 Напоминания"

func BtnsMenu() *telebot.ReplyMarkup {
	m := &telebot.ReplyMarkup{ResizeKeyboard: true}

	btnAdd := m.Text(BTN_ADD_QUESTION)
	btnMark := m.Text(BTN_MANAGMENT_QUESTION)
	btnSearch := m.Text(BTN_SEARCH)
	btnNext := m.Text(BTN_NEXT_QUESTION)
	btnNextTask := m.Text(BTN_NEXT_TASK)
	btnReminders := m.Text(StudyReminders)

	m.Reply(
		m.Row(btnNext, btnNextTask),
		m.Row(btnAdd, btnSearch),
		m.Row(btnMark, btnReminders),
	)

	return m
}
