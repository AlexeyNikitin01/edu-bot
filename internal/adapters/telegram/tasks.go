package telegram

import (
	"context"
	"errors"
	"strconv"

	"bot/internal/adapters/telegram/question"
	"bot/internal/adapters/telegram/tags"
	"bot/internal/adapters/telegram/task"
	"bot/internal/application/study"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v3"
)

const PracticeTopic = "practice_topic"

type Tasks struct {
	service study.Practice
	observe func(context.Context, func(context.Context) error) error
}

func NewTasks(service study.Practice, observe func(context.Context, func(context.Context) error) error) Tasks {
	return Tasks{service: service, observe: observe}
}

func (a Tasks) Topics(c telebot.Context) error {
	return a.action(c, func(ctx context.Context, id learner.ID) error {
		topics, err := a.service.Topics(ctx, id)
		if err != nil {
			return err
		}

		if len(topics) == 0 {
			return c.Send(task.MsgNoTagsAvailable)
		}

		keyboard := &telebot.ReplyMarkup{}

		rows := make([]telebot.Row, 0, len(topics))
		for _, topic := range topics {
			rows = append(rows, keyboard.Row(keyboard.Data(topic.Name, PracticeTopic, strconv.FormatInt(topic.ID, 10))))
		}

		keyboard.Inline(rows...)

		return c.Send(tags.MSG_LIST_TAGS, keyboard)
	})
}

func (a Tasks) Next(byID bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.action(c, func(ctx context.Context, id learner.ID) error {
			topic := ports.Topic{Name: c.Data()}

			if byID {
				var err error

				topic.ID, err = strconv.ParseInt(topic.Name, 10, 64)
				if err != nil || topic.ID <= 0 {
					return ports.ErrNotFound
				}
			}

			card, err := a.service.Next(ctx, id, topic)
			if err != nil {
				return err
			}

			return c.Send(reviewText(card, false), telebot.ModeMarkdownV2, taskButtons(card, false))
		})
	}
}

func (a Tasks) View(show bool) telebot.HandlerFunc {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Card(ctx, id, q)
		if err != nil {
			return err
		}

		return c.Edit(reviewText(card, show), telebot.ModeMarkdownV2, taskButtons(card, show))
	})
}

func (a Tasks) Skip(c telebot.Context) error {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Skip(ctx, id, q)
		if errors.Is(err, ports.ErrNotFound) {
			return c.Edit(task.MsgAllTasksCompleted)
		}

		if err != nil {
			return err
		}

		return c.Edit(reviewText(card, false), telebot.ModeMarkdownV2, taskButtons(card, false))
	})(c)
}

func (a Tasks) Rate(correct bool) telebot.HandlerFunc {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Rate(ctx, id, q, correct, reviewEvent(c))
		if err != nil {
			return err
		}

		return c.Edit(reviewText(card, true), telebot.ModeMarkdownV2, taskNavigation(card))
	})
}

func (a Tasks) Toggle(c telebot.Context) error {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Toggle(ctx, id, q)
		if err != nil {
			return err
		}

		return c.Edit(reviewText(card, false), telebot.ModeMarkdownV2, taskButtons(card, false))
	})(c)
}

func (a Tasks) Drop(c telebot.Context) error {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Drop(ctx, id, q)
		if err != nil {
			return err
		}

		if err = c.Delete(); err != nil {
			return err
		}

		return c.Send(task.MSG_SUCESS_DELETE_QUESTION, taskNavigation(card))
	})(c)
}

func (a Tasks) forQuestion(action func(context.Context, telebot.Context, learner.ID, int64) error) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.action(c, func(ctx context.Context, id learner.ID) error {
			q, err := strconv.ParseInt(c.Data(), 10, 64)
			if err != nil || q <= 0 {
				return ports.ErrNotFound
			}

			return action(ctx, c, id, q)
		})
	}
}

func (a Tasks) action(c telebot.Context, action func(context.Context, learner.ID) error) error {
	err := a.observe(getContext(c), func(ctx context.Context) error {
		return action(ctx, learner.ID(c.Sender().ID))
	})
	if err == nil {
		return nil
	}

	if errors.Is(err, ports.ErrNotFound) {
		return c.Send(task.MsgAllTasksCompleted)
	}

	return c.Send("Не удалось выполнить действие с задачей.")
}

func taskButtons(card ports.Card, show bool) *telebot.ReplyMarkup {
	keyboard := &telebot.ReplyMarkup{}
	wire := strconv.FormatInt(card.ID, 10)

	answer := keyboard.Data(task.BtnShowAnswer, task.INLINE_SHOW_ANSWER_TASK, wire)
	if show {
		answer = keyboard.Data(task.BtnTurnAnswer, task.INLINE_TURN_ANSWER_TASK, wire)
	}

	label := task.BtnRepeatLabel
	if card.Active {
		label = task.BtnEduLabel
	}

	keyboard.Inline(keyboard.Row(answer),
		keyboard.Row(keyboard.Data(task.BtnEasy, task.INLINE_REMEMBER_HIGH_TASK, wire),
			keyboard.Data(task.BtnSkipTask, task.INLINE_SKIP_TASK, wire), keyboard.Data(task.BtnForgot, task.INLINE_FORGOT_HIGH_TASK, wire)),
		keyboard.Row(keyboard.Data(label, task.INLINE_BTN_REPEAT_TASK_AFTER_POLL, wire), keyboard.Data(task.BtnDelete, task.INLINE_BTN_DELETE_TASK_AFTER_POLL, wire),
			keyboard.Data(task.BtnEdit, question.INLINE_EDIT_QUESTION, wire)))

	return keyboard
}

func taskNavigation(card ports.Card) *telebot.ReplyMarkup {
	keyboard := &telebot.ReplyMarkup{}
	keyboard.Inline(keyboard.Row(keyboard.Data(task.BtnNextTask, PracticeTopic, strconv.FormatInt(card.TagID, 10))))

	return keyboard
}
