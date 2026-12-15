package ports

import (
	"bot/internal/adapters/telegram"
	catalogapp "bot/internal/application/catalog"
	"bot/internal/ports/menu"
	"bot/internal/ports/question"
	"bot/internal/ports/tags"
	"bot/internal/ports/task"
	"gopkg.in/telebot.v3"
	"strings"
)

func routers(b *telebot.Bot, catalog telegram.Catalog, review telegram.Review, practice telegram.Tasks) {
	setupCommandHandlers(b)
	questionHandlerCRUD(b, catalog, review, practice)
	tagHandlersCRUD(b, catalog)
	setupEditHandlers(b, catalog)
	setupTaskHandlers(b, practice)
	setupContentHandlers(b, catalog, review)
}

func setupCommandHandlers(b *telebot.Bot) {
	b.Handle(question.CMD_START, func(ctx telebot.Context) error {
		return ctx.Send(question.MSG_GRETING, menu.BtnsMenu())
	})
}

func questionHandlerCRUD(b *telebot.Bot, catalog telegram.Catalog, review telegram.Review, practice telegram.Tasks) {
	// Создание вопросов
	b.Handle(telebot.OnText, processBtnsMenu(catalog, review, practice))
	b.Handle(question.CMD_CANCEL, catalog.Cancel)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_SELECT_TAG}, catalog.SelectTag)
	b.Handle(&telebot.InlineButton{Unique: telegram.SelectTagID}, catalog.PickTagID)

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

func tagHandlersCRUD(b *telebot.Bot, catalog telegram.Catalog) {
	// Основные кнопки тегов
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BTN_TAGS}, catalog.Begin)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BACK_TAGS}, catalog.TagPage)
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_PAUSE_TAG}, catalog.TagAction(false, true))
	b.Handle(&telebot.InlineButton{Unique: tags.INLINE_BTN_DELETE_QUESTIONS_BY_TAG}, catalog.TagAction(true, false))
	b.Handle(&telebot.InlineButton{Unique: telegram.DeleteTagID}, catalog.TagAction(true, true))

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

func setupEditHandlers(b *telebot.Bot, catalog telegram.Catalog) {
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_QUESTION}, catalog.EditMenu)
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_NAME_QUESTION}, catalog.BeginEdit(catalogapp.QuestionTitle))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_NAME_TAG_QUESTION}, catalog.BeginEdit(catalogapp.QuestionTag))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_EDIT_ANSWER_QUESTION}, catalog.BeginEdit(catalogapp.AnswerText))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_SHOW_CURRENT_VALUE}, catalog.CurrentValue(true))
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_COLLAPSE_VALUE}, catalog.CurrentValue(false))
}

func setupTaskHandlers(b *telebot.Bot, practice telegram.Tasks) {
	b.Handle(&telebot.InlineButton{Unique: question.INLINE_BTN_TASK_BY_TAG}, practice.Next(false))
	b.Handle(&telebot.InlineButton{Unique: telegram.PracticeTopic}, practice.Next(true))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_REMEMBER_HIGH_TASK}, practice.Rate(true))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_FORGOT_HIGH_TASK}, practice.Rate(false))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_NEXT_TASK}, practice.Next(false))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_SKIP_TASK}, practice.Skip)
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_SHOW_ANSWER_TASK}, practice.View(true))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_TURN_ANSWER_TASK}, practice.View(false))
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_BTN_REPEAT_TASK_AFTER_POLL}, practice.Toggle)
	b.Handle(&telebot.InlineButton{Unique: task.INLINE_BTN_DELETE_TASK_AFTER_POLL}, practice.Drop)
}

func setupContentHandlers(b *telebot.Bot, catalog telegram.Catalog, review telegram.Review) {
	b.Handle(telebot.OnDocument, catalog.Import)
	b.Handle(telebot.OnPollAnswer, review.Poll)
}

func processBtnsMenu(catalog telegram.Catalog, review telegram.Review, practice telegram.Tasks) func(telebot.Context) error {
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

		text := ctxBot.Text()

		if strings.Contains(text, ";") && len(strings.Split(text, ";")) >= 3 {
			return catalog.Import(ctxBot)
		}

		switch ctxBot.Text() {
		case menu.BTN_ADD_QUESTION:
			return catalog.Begin(ctxBot)
		case menu.BTN_MANAGMENT_QUESTION:
			return catalog.TagList(ctxBot)
		case menu.BTN_ADD_CSV:
			return ctxBot.Send(question.MSG_CSV, telebot.ModeHTML)
		case menu.BTN_NEXT_TASK:
			return practice.Topics(ctxBot)
		case menu.BTN_NEXT_QUESTION:
			return review.Next(ctxBot)
		default:
			return ctxBot.Send(menu.MSG_WRONG_BTN, menu.BtnsMenu())
		}
	}
}
