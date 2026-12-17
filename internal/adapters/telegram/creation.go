package telegram

import (
	"context"
	"errors"
	"html"
	"strings"

	"bot/internal/adapters/telegram/menu"
	"bot/internal/adapters/telegram/question"
	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	domainquestion "bot/internal/domain/question"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

type Catalog struct {
	creation      *catalog.Creation
	manage        *catalog.Management
	manageObserve func(context.Context, func(context.Context) error) error
	showTags      telebot.HandlerFunc
	create        func(context.Context, func(context.Context) error) error
	browse        *browseSessions
}

func NewCatalog(creation *catalog.Creation, showTags telebot.HandlerFunc, create func(context.Context, func(context.Context) error) error) Catalog {
	return Catalog{creation: creation, showTags: showTags, create: create, browse: &browseSessions{states: make(map[learner.ID]browseState)}}
}

func (a Catalog) Draft(c telebot.Context) (ports.Draft, bool, error) {
	return a.creation.Load(getContext(c), learner.ID(c.Sender().ID))
}

func (a Catalog) Begin(c telebot.Context) error {
	err := a.create(getContext(c), func(ctx context.Context) error {
		return a.creation.Begin(ctx, learner.ID(c.Sender().ID))
	})
	if err != nil {
		return a.draftError(c, 0, err)
	}

	if err := c.Send("➕ <b>Новый вопрос</b>\n<i>Шаг 1 из 3</i>", telebot.ModeHTML, &telebot.ReplyMarkup{RemoveKeyboard: true}); err != nil {
		return err
	}

	return a.showTags(c)
}

func (a Catalog) Cancel(c telebot.Context) error {
	err := a.create(getContext(c), func(ctx context.Context) error {
		return a.creation.Cancel(ctx, learner.ID(c.Sender().ID))
	})
	if err != nil {
		return a.draftError(c, 0, err)
	}

	return c.Send(question.MSG_CANCEL, menu.BtnsMenu())
}

func (a Catalog) Text(c telebot.Context) error {
	if strings.TrimSpace(c.Text()) == question.CMD_CANCEL {
		return a.Cancel(c)
	}

	return a.advance(c, c.Text(), false)
}

func (a Catalog) SelectTag(c telebot.Context) error {
	return a.selectTag(c, c.Data())
}

func (a Catalog) advance(c telebot.Context, text string, tagButton bool) error {
	var step ports.Step

	err := a.create(getContext(c), func(ctx context.Context) error {
		var err error

		step, err = a.creation.Advance(ctx, learner.ID(c.Sender().ID), text, tagButton)

		return err
	})
	if err != nil {
		return a.draftError(c, step, err)
	}

	switch step {
	case ports.TitleStep:
		message := question.MSG_ADD_QUESTION

		if tagButton {
			_ = c.Delete()
			message = "Тег: <i>" + html.EscapeString(strings.TrimSpace(text)) + "</i>" + "\n\n" + message
		}

		return c.Send(message, telebot.ModeHTML, &telebot.ReplyMarkup{RemoveKeyboard: true})
	case ports.AnswerStep:
		return c.Send(question.MSG_ADD_CORRECT_ANSWER, telebot.ModeHTML, &telebot.ReplyMarkup{RemoveKeyboard: true})
	case ports.CompleteStep:
		return c.Send(question.MSG_SUCCESS, menu.BtnsMenu())
	}

	return nil
}

func (a Catalog) draftError(c telebot.Context, step ports.Step, err error) error {
	switch {
	case errors.Is(err, domainquestion.ErrTextTooLong):
		return c.Send(domainquestion.ErrTextTooLong.Error() + " Отправьте сокращённый текст.")
	case errors.Is(err, catalog.ErrDraftCleanup):
		return c.Send(question.MSG_SUCCESS+"\nЧтобы закрыть черновик, отправьте /cancel.", menu.BtnsMenu())
	case errors.Is(err, ports.ErrSaveUnknown):
		return c.Send("Сохранение не подтвердилось. Проверьте карточку в разделе «Мои вопросы». Если её там нет, отправьте /cancel и создайте вопрос заново.", menu.BtnsMenu())
	case errors.Is(err, catalog.ErrNoDraft):
		return c.Send("Черновик больше недоступен. Нажмите «Новый вопрос», чтобы начать заново.", menu.BtnsMenu())
	case errors.Is(err, catalog.ErrWrongStep):
		return c.Send("Продолжите с текущего шага или отправьте /cancel, чтобы начать заново.")
	case errors.Is(err, catalog.ErrEmptyInput) && step == ports.TagStep:
		return a.showTags(c)
	case errors.Is(err, catalog.ErrEmptyInput):
		return c.Send("Отправьте текст, чтобы продолжить.")
	default:
		return c.Send("Не получилось сохранить изменения. Попробуйте ещё раз.")
	}
}
