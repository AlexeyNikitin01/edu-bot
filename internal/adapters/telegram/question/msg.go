package question

const (
	MSG_SUCESS_DELETE_QUESTION = "Карточка удалена."

	INLINE_BTN_REPEAT_QUESTION                 = "toggle_repeat"
	INLINE_BTN_DELETE_QUESTION                 = "delete_question"
	INLINE_BTN_DELETE_QUESTION_AFTER_POLL      = "delete_question_after_poll"
	INLINE_BTN_DELETE_QUESTION_AFTER_POLL_HIGH = "delete_question_after_poll_high"
	INLINE_BTN_REPEAT_QUESTION_AFTER_POLL_HIGH = "repeat_question_after_poll_high"
	INLINE_FORGOT_HIGH_QUESTION                = "forgot_high_question"
	INLINE_REMEMBER_HIGH_QUESTION              = "remember_high_question"
	INLINE_NEXT_QUESTION                       = "next_question"
	INLINE_EDIT_QUESTION                       = "edit_question"
	INLINE_EDIT_NAME_QUESTION                  = "inline_edit_name_question"
	INLINE_EDIT_ANSWER_QUESTION                = "inline_edit_answer_question"
	INLINE_EDIT_NAME_TAG_QUESTION              = "inline_edit_name_tag_question"
	INLINE_BTN_QUESTION_PAGE                   = "inline_btn_page"
	INLINE_SHOW_ANSWER                         = "show_answer"
	INLINE_TURN_ANSWER                         = "turn_answer"
	INLINE_BTN_TASK_BY_TAG                     = "inline_btn_task_by_tag"
	INLINE_SHOW_CURRENT_VALUE                  = "show_current_value"
	INLINE_COLLAPSE_VALUE                      = "collapse_value"

	INLINE_NAME_DELETE_AFTER_POLL = "🗑️"
	INLINE_NAME_REPEAT_AFTER_POLL = "️ПОВТОРЕНИЕ"
	INLINE_NAME_DELETE            = "Удалить"

	MSG_GRETING = "📚 <b>Повторение и практика</b>\n\n" +
		"<b>🔁 Повторить вопрос</b> — получить готовый вопрос или узнать, сколько осталось ждать.\n" +
		"<b>🧩 Решить задачу</b> — выбрать тег и задачу.\n\n" +
		"<i>Чтобы добавить карточку в практику, начните её текст со слова «ЗАДАЧА».</i>"

	CMD_START         = "/start"
	CMD_CANCEL string = "/cancel"

	MSG_FORGOT      = "Сложно"
	MSG_REMEMBER    = "Легко"
	BtnShowAnswer   = "Показать ответ"
	BtnHideAnswer   = "Скрыть ответ"
	BtnPauseRepeat  = "На паузу"
	BtnResumeRepeat = "Возобновить"
	BtnEdit         = "Изменить"

	// Сообщения для добавления вопросов
	MSG_ADD_QUESTION                   = "✍️ <b>Напишите вопрос</b>\n<i>Шаг 2 из 3</i>\n\nЧтобы выйти, отправьте /cancel."
	MSG_ADD_CORRECT_ANSWER             = "✍️ <b>Напишите правильный ответ</b>\n<i>Шаг 3 из 3</i>\n\nЧтобы выйти, отправьте /cancel."
	MSG_CANCEL                         = "Действие отменено. Вы снова в главном меню."
	MSG_SUCCESS                        = "Вопрос сохранён и добавлен в расписание повторений."
	MSG_EDIT                           = "<b>Введите новое значение для или нажмите /cancel для отмены:</b>\n\n "
	MSG_SUCCESS_UPDATE_NAME_QUESTION   = "Текст вопроса сохранён."
	MSG_SUCCESS_UPDATE_ANSWER          = "Новый ответ сохранён."
	MSG_SUCCESS_UPDATE_TAG_BY_QUESTION = "Вопрос перенесён в другой тег."
	MSG_ADD_TAG                        = "🏷 Введите свой тэг или выберите из списка, или нажмите /cancel для отмены: "
	MSG_SUCCESS_UPDATE_TAG             = "Название тега сохранено."
	MSG_EDIT_TAG_BY_QUESTION           = "Выберите или введите свой тэг или нажмите /cancel для отмены: "

	// Сообщения для списка вопросов
	MSG_LIST_QUESTION = "ВОПРОСЫ: "
	MSG_BACK_TAGS     = "← К тегам"

	// Константы пагинации вопросов
	QuestionsPerPage = 10
)
