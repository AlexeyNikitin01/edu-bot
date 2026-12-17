package telegram

import (
	"context"
	"errors"
	"strconv"

	"bot/internal/adapters/telegram/question"
	"bot/internal/adapters/telegram/task"
	"bot/internal/application/study"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

const PracticeTopic = "practice_topic"

type Tasks struct {
	service study.Practice
	observe func(context.Context, func(context.Context) error) error
}

func NewTasks(service study.Practice, observe func(context.Context, func(context.Context) error) error) Tasks {
	return Tasks{service: service, observe: observe}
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

			return c.Send(taskText(card, false), telebot.ModeHTML, taskButtons(card, false))
		})
	}
}

func (a Tasks) Open(c telebot.Context) error {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Card(ctx, id, q)
		if err != nil {
			return err
		}
		return c.Send(taskText(card, false), telebot.ModeHTML, taskButtons(card, false))
	})(c)
}

func (a Tasks) View(show bool) telebot.HandlerFunc {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Card(ctx, id, q)
		if err != nil {
			return err
		}

		return c.Edit(taskText(card, show), telebot.ModeHTML, taskButtons(card, show))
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

		return c.Edit(taskText(card, false), telebot.ModeHTML, taskButtons(card, false))
	})(c)
}

func (a Tasks) Rate(correct bool) telebot.HandlerFunc {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Rate(ctx, id, q, correct, reviewEvent(c))
		if err != nil {
			return err
		}

		return c.Edit(taskText(card, true), telebot.ModeHTML, taskNavigation(card))
	})
}

func (a Tasks) Toggle(c telebot.Context) error {
	return a.forQuestion(func(ctx context.Context, c telebot.Context, id learner.ID, q int64) error {
		card, err := a.service.Toggle(ctx, id, q)
		if err != nil {
			return err
		}

		return c.Edit(taskText(card, false), telebot.ModeHTML, taskButtons(card, false))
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

	return c.Send("Не получилось обновить задачу. Попробуйте ещё раз.")
}

func taskText(card ports.Card, show bool) string {
	return cardText(card, "🧩 Задача", show)
}

func taskButtons(card ports.Card, show bool) *telebot.ReplyMarkup {
	keyboard := &telebot.ReplyMarkup{}
	wire := strconv.FormatInt(card.ID, 10)

	answer := keyboard.Data(question.BtnShowAnswer, task.INLINE_SHOW_ANSWER_TASK, wire)
	if show {
		answer = keyboard.Data(question.BtnHideAnswer, task.INLINE_TURN_ANSWER_TASK, wire)
	}

	label := question.BtnResumeRepeat
	if card.Active {
		label = question.BtnPauseRepeat
	}

	keyboard.Inline(keyboard.Row(answer, keyboard.Data(task.BtnSkipTask, task.INLINE_SKIP_TASK, wire)),
		ratingRow(task.INLINE_REMEMBER_HIGH_TASK, task.INLINE_FORGOT_HIGH_TASK, wire),
		keyboard.Row(keyboard.Data(question.BtnEdit, question.INLINE_EDIT_QUESTION, wire),
			keyboard.Data(label, task.INLINE_BTN_REPEAT_TASK_AFTER_POLL, wire),
			keyboard.Data(question.INLINE_NAME_DELETE, task.INLINE_BTN_DELETE_TASK_AFTER_POLL, wire)))

	return keyboard
}

func taskNavigation(card ports.Card) *telebot.ReplyMarkup {
	keyboard := &telebot.ReplyMarkup{}
	keyboard.Inline(keyboard.Row(keyboard.Data(task.BtnNextTask, PracticeTopic, strconv.FormatInt(card.TagID, 10))))

	return keyboard
}
