package telegram

import (
	"bot/internal/adapters/telegram/menu"
	"bot/internal/adapters/telegram/question"
	"bot/internal/adapters/telegram/tags"
	"bot/internal/adapters/telegram/task"
	catalogapp "bot/internal/application/catalog"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

func routers(b *telebot.Bot, catalog Catalog, review Review, practice Tasks, start ...telebot.MiddlewareFunc) {
	setupCommandHandlers(b, catalog, start...)
	questionHandlerCRUD(b, catalog, review, practice)
	tagHandlersCRUD(b, catalog)
	setupEditHandlers(b, catalog)
	setupTaskHandlers(b, catalog, practice)
	b.Handle(telebot.OnPollAnswer, review.Poll)
	b.Handle("/search", catalog.searchCommand)
	b.Handle(&telebot.InlineButton{Unique: browseStart}, catalog.browseFromButton)
	b.Handle(&telebot.InlineButton{Unique: browseAction}, catalog.handleBrowse)
	b.Handle(&telebot.InlineButton{Unique: browseQuestionAction}, catalog.changeBrowseQuestion)
}

func setupCommandHandlers(b *telebot.Bot, catalog Catalog, start ...telebot.MiddlewareFunc) {
	b.Handle(question.CMD_START, func(ctx telebot.Context) error {
		catalog.stopBrowseInput(ctx)
		return ctx.Send(question.MSG_GRETING, telebot.ModeHTML, menu.BtnsMenu())
	}, start...)
}

func questionHandlerCRUD(b *telebot.Bot, catalog Catalog, review Review, practice Tasks) {
	// Создание вопросов
	b.Handle(telebot.OnText, processBtnsMenu(catalog, review))
	b.Handle(question.CMD_CANCEL, func(c telebot.Context) error {
		catalog.stopBrowseInput(c)
		return catalog.Cancel(c)
	})
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_SELECT_TAG}, catalog.SelectTag)
	b.Handle(&telebot.InlineButton{Unique: SelectTagID}, catalog.PickTagID)

	// Чтение вопросов
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_NEXT_QUESTION}, review.Next)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BTN_QUESTION_BY_TAG}, catalog.Questions(true))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_SHOW_ANSWER}, review.View(true))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_TURN_ANSWER}, review.View(false))

	// Обновление вопросов
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_REPEAT_QUESTION}, catalog.QuestionAction(false))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_REMEMBER_HIGH_QUESTION}, review.Rate(true))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_REPEAT_QUESTION_AFTER_POLL_HIGH}, review.Toggle)

	// Удаление вопросов
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_DELETE_QUESTION}, catalog.QuestionAction(true))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_DELETE_QUESTION_AFTER_POLL_HIGH}, review.Drop)
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_FORGOT_HIGH_QUESTION}, review.Rate(false))

	// Пагинация вопросов
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_QUESTION_PAGE + "_prev"}, catalog.Questions(false))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_QUESTION_PAGE + "_next"}, catalog.Questions(false))
	b.Handle(&telebot.InlineButton{Unique: "catalog_time"}, func(c telebot.Context) error { return c.Respond() })
}

func tagHandlersCRUD(b *telebot.Bot, catalog Catalog) {
	// Основные кнопки тегов
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BTN_TAGS}, catalog.Begin)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BACK_TAGS}, catalog.TagPage)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_PAUSE_TAG}, catalog.TagAction(false, true))
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BTN_DELETE_QUESTIONS_BY_TAG}, catalog.TagAction(true, false))
	b.Handle(&telebot.InlineButton{Unique: DeleteTagID}, catalog.TagAction(true, true))
	b.Handle(&telebot.InlineButton{Unique: tagAudioID}, catalog.ToggleTagAudio)

	// Пагинация тегов
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_PAGINATION_PREV}, catalog.TagPage)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_PAGINATION_NEXT}, catalog.TagPage)

	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_EDIT_TAG}, catalog.BeginEdit(catalogapp.TagName))

	// Обработка отсутствия тегов
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_NO_TAGS}, func(botCtx telebot.Context) error {
		return botCtx.Respond(&telebot.CallbackResponse{
			Text:      task.MsgNoTagsAvailable,
			ShowAlert: true,
		})
	})
}

func setupEditHandlers(b *telebot.Bot, catalog Catalog) {
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_QUESTION}, catalog.EditMenu)
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_NAME_QUESTION}, catalog.BeginEdit(catalogapp.QuestionTitle))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_NAME_TAG_QUESTION}, catalog.BeginEdit(catalogapp.QuestionTag))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_ANSWER_QUESTION}, catalog.BeginEdit(catalogapp.AnswerText))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_SHOW_CURRENT_VALUE}, catalog.CurrentValue(true))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_COLLAPSE_VALUE}, catalog.CurrentValue(false))
}

func setupTaskHandlers(b *telebot.Bot, catalog Catalog, practice Tasks) {
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_TASK_BY_TAG}, practice.Next(false))
	nextByTag := practice.Next(true)
	b.Handle(&telebot.InlineButton{Unique: PracticeTopic}, func(c telebot.Context) error {
		catalog.stopBrowseInput(c)
		if err := c.Respond(); err != nil {
			return err
		}

		return nextByTag(c)
	})
	b.Handle(&telebot.InlineButton{Unique: practiceCard}, practice.Open)
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_REMEMBER_HIGH_TASK}, practice.Rate(true))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_FORGOT_HIGH_TASK}, practice.Rate(false))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_NEXT_TASK}, practice.Next(false))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_SKIP_TASK}, practice.Skip)
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_SHOW_ANSWER_TASK}, practice.View(true))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_TURN_ANSWER_TASK}, practice.View(false))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_BTN_REPEAT_TASK_AFTER_POLL}, practice.Toggle)
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_BTN_DELETE_TASK_AFTER_POLL}, practice.Drop)
}

func processBtnsMenu(catalog Catalog, review Review) func(telebot.Context) error {
	return func(ctxBot telebot.Context) error {
		if ctxBot.Sender() == nil {
			return ctxBot.Send(menu.MSG_WRONG_BTN, menu.BtnsMenu())
		}

		draft, found, err := catalog.Draft(ctxBot)
		if err != nil {
			return err
		}

		if found && draft.Step > 0 {
			if draft.Editing() {
				return catalog.EditText(ctxBot)
			}

			return catalog.Text(ctxBot)
		}

		switch ctxBot.Text() {
		case menu.BTN_ADD_QUESTION, "➕ Вопрос":
			catalog.stopBrowseInput(ctxBot)
			return catalog.Begin(ctxBot)
		case menu.BTN_MANAGMENT_QUESTION, "📚 Управление":
			catalog.stopBrowseInput(ctxBot)
			return catalog.TagList(ctxBot)
		case menu.BTN_SEARCH:
			return catalog.startBrowse(ctxBot, browseState{filter: ports.BrowseFilter{Kind: ports.BrowseTags}})
		case menu.BTN_NEXT_TASK, "🧐Получить задачу":
			return catalog.startBrowse(ctxBot, browseState{filter: ports.BrowseFilter{Kind: ports.BrowseTaskTags}, practice: true})
		case menu.BTN_NEXT_QUESTION, "🔁 Повторить", "🌀 Дальше":
			catalog.stopBrowseInput(ctxBot)
			return review.Next(ctxBot)
		default:
			if handled, err := catalog.browseText(ctxBot); handled {
				return err
			}
			return ctxBot.Send(menu.MSG_WRONG_BTN, menu.BtnsMenu())
		}
	}
}
