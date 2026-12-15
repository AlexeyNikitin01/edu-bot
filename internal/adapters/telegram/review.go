package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bot/internal/adapters/telegram/question"
	"bot/internal/application/study"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v3"
)

type Review struct {
	service *study.Review
	observe func(context.Context, func(context.Context) error) error
}

func NewReview(service *study.Review, observe func(context.Context, func(context.Context) error) error) Review {
	return Review{service: service, observe: observe}
}

type Delivery struct {
	bot     *telebot.Bot
	observe func(context.Context, func(context.Context) error) error
}

func NewDelivery(bot *telebot.Bot, observe func(context.Context, func(context.Context) error) error) Delivery {
	return Delivery{bot: bot, observe: observe}
}

func (d Delivery) Send(ctx context.Context, id learner.ID, card ports.Card, owner string) ports.SendOutcome {
	if ctx.Err() != nil {
		return ports.Rejected
	}

	err := d.observe(ctx, func(context.Context) error {
		_, err := d.bot.Send(&telebot.User{ID: int64(id)}, reviewText(card, false), telebot.ModeMarkdownV2, reviewButtons(card, owner, false))
		return err
	})

	return deliveryOutcome(err)
}

func deliveryOutcome(err error) ports.SendOutcome {
	if err == nil {
		return ports.Sent
	}

	var (
		apiError *telebot.Error
		flood    telebot.FloodError
	)
	if errors.As(err, &flood) || errors.As(err, &apiError) && apiError.Code >= 400 && apiError.Code < 500 {
		return ports.Rejected
	}

	return ports.Unknown
}

func reviewData(id int64, owner string) string {
	return strconv.FormatInt(id, 10) + ":" + owner
}

func decodeReviewData(data string) (int64, string, error) {
	number, owner, _ := strings.Cut(data, ":")

	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil || id <= 0 {
		return 0, "", ports.ErrNotFound
	}

	return id, owner, nil
}

func reviewText(card ports.Card, show bool) string {
	text := question.EscapeMarkdown(card.Tag + ": " + card.Text)
	if show {
		text += "\n\n" + question.EscapeMarkdown(card.Answer)
	}

	return text
}

func reviewButtons(card ports.Card, owner string, show bool) *telebot.ReplyMarkup {
	data := reviewData(card.ID, owner)
	m := &telebot.ReplyMarkup{}

	answer := m.Data(question.BtnShowAnswer, question.INLINE_SHOW_ANSWER, data)
	if show {
		answer = m.Data("📝 Свернуть ответ", question.INLINE_TURN_ANSWER, data)
	}

	label := "🔔"
	if card.Active {
		label = "💤"
	}

	m.Inline(m.Row(answer),
		m.Row(m.Data("😎 "+question.MSG_REMEMBER, question.INLINE_REMEMBER_HIGH_QUESTION, data), m.Data("😵 "+question.MSG_FORGOT, question.INLINE_FORGOT_HIGH_QUESTION, data)),
		m.Row(m.Data(label, question.INLINE_BTN_REPEAT_QUESTION_AFTER_POLL_HIGH, data), m.Data(question.INLINE_NAME_DELETE, question.INLINE_BTN_DELETE_QUESTION_AFTER_POLL_HIGH, data)),
	)

	return m
}

func (a Review) View(show bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		data := c.Data()
		if separator := strings.IndexByte(data, '_'); separator >= 0 && (strings.IndexByte(data, ':') < 0 || separator < strings.IndexByte(data, ':')) {
			data = data[:separator]
		}

		return a.cardActionWithData(c, data, func(ctx context.Context, id learner.ID, questionID int64, owner string) error {
			card, err := a.service.Card(ctx, id, questionID)
			if err != nil {
				return err
			}

			return c.Edit(reviewText(card, show), telebot.ModeMarkdownV2, reviewButtons(card, owner, show))
		})
	}
}

func (a Review) Rate(correct bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.cardAction(c, func(ctx context.Context, id learner.ID, questionID int64, owner string) error {
			state, err := a.service.Rate(ctx, id, ports.Rating{QuestionID: questionID, Correct: correct, Owner: owner, Event: reviewEvent(c)})
			if err != nil {
				return err
			}

			text := "😵 " + question.MSG_FORGOT
			if correct {
				text = "✅ " + question.MSG_REMEMBER + " " + question.TimeLeft(time.Until(state.Next))
			}

			if err = c.Edit(&telebot.ReplyMarkup{InlineKeyboard: [][]telebot.InlineButton{{{Text: text, Data: strconv.FormatInt(questionID, 10)}}}}); err != nil && !errors.Is(err, telebot.ErrMessageNotModified) {
				return err
			}

			if !correct {
				return nil
			}

			card, err := a.service.Card(ctx, id, questionID)
			if err != nil || card.Task {
				return err
			}

			next, err := a.service.Nearest(ctx, id)
			if err != nil {
				return err
			}

			if next.After(time.Now().Add(time.Minute)) {
				return sendNextTime(c, next)
			}

			return nil
		})
	}
}

func reviewEvent(c telebot.Context) string {
	if update := c.Update().ID; update > 0 {
		return "update:" + strconv.Itoa(update)
	}

	if callback := c.Callback(); callback != nil && callback.ID != "" {
		return "callback:" + callback.ID
	}

	return ""
}

func (a Review) Poll(c telebot.Context) error {
	poll := c.PollAnswer()
	if poll == nil || poll.Sender == nil || len(poll.Options) == 0 {
		return nil
	}

	err := a.observe(getContext(c), func(ctx context.Context) error {
		_, err := a.service.Rate(ctx, learner.ID(poll.Sender.ID), ports.Rating{PollID: poll.PollID, Option: poll.Options[0], Event: reviewEvent(c)})
		return err
	})
	if errors.Is(err, ports.ErrNotFound) {
		return nil
	}

	return err
}

func (a Review) Next(c telebot.Context) error {
	var next time.Time

	err := a.observe(getContext(c), func(ctx context.Context) error {
		var err error

		next, err = a.service.Next(ctx, learner.ID(c.Sender().ID))

		return err
	})
	if err != nil {
		return c.Send("Не удалось получить срок следующего повторения.")
	}

	if err = c.Send(question.MSG_NEXT_QUESTION); err != nil {
		return err
	}

	if next.After(time.Now()) {
		return sendNextTime(c, next)
	}

	return nil
}

func sendNextTime(c telebot.Context, next time.Time) error {
	return c.Send(fmt.Sprintf("⏳ Следующий вопрос будет доступен через: %s", question.TimeLeft(time.Until(next))))
}

func (a Review) Drop(c telebot.Context) error {
	return a.cardAction(c, func(ctx context.Context, id learner.ID, questionID int64, owner string) error {
		if err := a.service.Drop(ctx, id, questionID, owner); err != nil {
			return err
		}

		if err := c.Delete(); err != nil {
			return err
		}

		return c.Send(question.MSG_SUCESS_DELETE_QUESTION)
	})
}

func (a Review) Toggle(c telebot.Context) error {
	return a.cardAction(c, func(ctx context.Context, id learner.ID, questionID int64, owner string) error {
		if err := a.service.Toggle(ctx, id, questionID); err != nil {
			return err
		}

		card, err := a.service.Card(ctx, id, questionID)
		if err != nil {
			return err
		}

		return c.Edit(reviewButtons(card, owner, false))
	})
}

func (a Review) cardAction(c telebot.Context, action func(context.Context, learner.ID, int64, string) error) error {
	return a.cardActionWithData(c, c.Data(), action)
}

func (a Review) cardActionWithData(c telebot.Context, data string, action func(context.Context, learner.ID, int64, string) error) error {
	id, owner, err := decodeReviewData(data)
	if err == nil {
		err = a.observe(getContext(c), func(ctx context.Context) error {
			return action(ctx, learner.ID(c.Sender().ID), id, owner)
		})
	}

	if err != nil {
		message := "Не удалось выполнить действие."
		if errors.Is(err, study.ErrStale) {
			message = "Эта карточка уже не ожидает ответа."
		}

		return c.Respond(&telebot.CallbackResponse{Text: message})
	}

	return nil
}
