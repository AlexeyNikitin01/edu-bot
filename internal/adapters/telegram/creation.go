package telegram

import (
	"context"
	"errors"
	"io"
	"strings"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/middleware"
	"bot/internal/ports/menu"
	"bot/internal/ports/question"
	"gopkg.in/telebot.v3"
)

type Catalog struct {
	creation          *catalog.Creation
	manage            *catalog.Management
	manageObserve     func(context.Context, func(context.Context) error) error
	showTags          telebot.HandlerFunc
	create, importing func(context.Context, func(context.Context) error) error
	openFile          func(telebot.Context) (io.ReadCloser, error)
}

func NewCatalog(creation *catalog.Creation, showTags telebot.HandlerFunc, create, importing func(context.Context, func(context.Context) error) error) Catalog {
	return Catalog{creation: creation, showTags: showTags, create: create, importing: importing, openFile: openDocument}
}

func (a Catalog) Draft(c telebot.Context) (catalog.Draft, bool, error) {
	return a.creation.Load(middleware.GetContext(c), learner.ID(c.Sender().ID))
}

func (a Catalog) Begin(c telebot.Context) error {
	err := a.create(middleware.GetContext(c), func(ctx context.Context) error {
		return a.creation.Begin(ctx, learner.ID(c.Sender().ID))
	})
	if err != nil {
		return a.draftError(c, 0, err)
	}
	if err := c.Send("Создание вопроса: ", &telebot.ReplyMarkup{RemoveKeyboard: true}); err != nil {
		return err
	}
	return a.showTags(c)
}

func (a Catalog) Cancel(c telebot.Context) error {
	err := a.create(middleware.GetContext(c), func(ctx context.Context) error {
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
	var step catalog.Step
	err := a.create(middleware.GetContext(c), func(ctx context.Context) error {
		var err error
		step, err = a.creation.Advance(ctx, learner.ID(c.Sender().ID), text, tagButton)
		return err
	})
	if err != nil {
		return a.draftError(c, step, err)
	}
	switch step {
	case catalog.TitleStep:
		message := question.MSG_ADD_QUESTION
		if tagButton {
			_ = c.Delete()
			message = "Вы выбрали: " + strings.TrimSpace(text) + "\n" + message
		}
		return c.Send(message, &telebot.ReplyMarkup{RemoveKeyboard: true})
	case catalog.AnswerStep:
		return c.Send(question.MSG_ADD_CORRECT_ANSWER, &telebot.ReplyMarkup{RemoveKeyboard: true})
	case catalog.CompleteStep:
		return c.Send(question.MSG_SUCCESS, menu.BtnsMenu())
	}
	return nil
}

func (a Catalog) draftError(c telebot.Context, step catalog.Step, err error) error {
	switch {
	case errors.Is(err, catalog.ErrDraftCleanup):
		return c.Send(question.MSG_SUCCESS+"\nЧерновик можно закрыть командой /cancel.", menu.BtnsMenu())
	case errors.Is(err, catalog.ErrSaveUnknown):
		return c.Send("Проверьте карточку в списке по тегу. Закройте черновик командой /cancel перед повторным созданием.", menu.BtnsMenu())
	case errors.Is(err, catalog.ErrNoDraft):
		return c.Send("❌ Черновик не найден. Начните создание вопроса заново.", menu.BtnsMenu())
	case errors.Is(err, catalog.ErrWrongStep):
		return c.Send("Это действие недоступно на текущем шаге черновика.")
	case errors.Is(err, catalog.ErrEmptyInput) && step == catalog.TagStep:
		return a.showTags(c)
	case errors.Is(err, catalog.ErrEmptyInput):
		return c.Send("Введите непустое значение.")
	default:
		return c.Send("Не удалось выполнить действие. Повторите попытку.")
	}
}
