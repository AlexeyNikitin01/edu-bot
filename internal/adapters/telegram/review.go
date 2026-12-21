package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"bot/internal/adapters/telegram/question"
	"bot/internal/application/study"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

type Review struct {
	service  *study.Review
	dispatch study.Dispatch
	observe  func(context.Context, func(context.Context) error) error
	speech   cardSpeech
}

func NewReview(service *study.Review, dispatch study.Dispatch, observe func(context.Context, func(context.Context) error) error) Review {
	return Review{service: service, dispatch: dispatch, observe: observe}
}

func (a Review) WithCardAudio(audio *study.CardAudio, observe func(context.Context, func(context.Context) error) error) Review {
	a.speech = cardSpeech{audio: audio, observe: observe}
	return a
}

type Delivery struct {
	bot     *telebot.Bot
	observe func(context.Context, func(context.Context) error) error
	speech  cardSpeech
}

func NewDelivery(bot *telebot.Bot, observe func(context.Context, func(context.Context) error) error) Delivery {
	return Delivery{bot: bot, observe: observe}
}

func (d Delivery) WithCardAudio(audio *study.CardAudio, observe func(context.Context, func(context.Context) error) error) Delivery {
	d.speech = cardSpeech{audio: audio, observe: observe}
	return d
}

func (d Delivery) Send(ctx context.Context, id learner.ID, card ports.Card, owner string) ports.SendOutcome {
	if ctx.Err() != nil {
		return ports.Rejected
	}

	data, audioErr := d.speech.audio.Prepare(ctx, card, ports.QuestionAudio)
	if ctx.Err() != nil {
		return ports.Rejected
	}

	card.Shown++
	recipient := &telebot.User{ID: int64(id)}
	err := d.observe(ctx, func(ctx context.Context) error {
		if voice := voiceFromBytes(data); voice != nil {
			err := d.speech.run(ctx, func(context.Context) error {
				_, err := d.bot.Send(recipient, richReview(card, false, voice, nil, false), reviewButtons(card, owner, false))
				return err
			})
			if !richReviewRejected(err) || ctx.Err() != nil {
				return err
			}

			audioErr = ports.ErrAudioUnavailable
		}

		_, err := d.bot.Send(recipient, reviewTextWithAudioStatus(card, false, audioErr != nil), telebot.ModeHTML, reviewButtons(card, owner, false))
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
	return fmt.Sprintf("%s\n\n<b>Статистика</b>\nПоказов: %d · Верно: %d · Неверно: %d",
		cardText(card, "🔁 Вопрос", show), card.Shown, card.Correct, card.Wrong)
}

func cardText(card ports.Card, heading string, show bool) string {
	text := "<b>" + heading + "</b>"
	if card.Tag != "" {
		text += "\n<i>" + html.EscapeString(card.Tag) + "</i>"
	}
	text += "\n\n" + html.EscapeString(card.Text)
	if show {
		text += "\n\n<b>Ответ</b>\n<blockquote>" + html.EscapeString(card.Answer) + "</blockquote>"
	}

	return text
}

func reviewButtons(card ports.Card, owner string, show bool) *telebot.ReplyMarkup {
	data := reviewData(card.ID, owner)
	m := &telebot.ReplyMarkup{}

	answer := m.Data(question.BtnShowAnswer, question.INLINE_SHOW_ANSWER, data)
	if show {
		answer = m.Data(question.BtnHideAnswer, question.INLINE_TURN_ANSWER, data)
	}

	label := question.BtnResumeRepeat
	if card.Active {
		label = question.BtnPauseRepeat
	}

	edit := m.Data(question.BtnEdit, question.INLINE_EDIT_QUESTION, strconv.FormatInt(card.ID, 10))
	m.Inline(m.Row(answer, edit),
		ratingRow(question.INLINE_REMEMBER_HIGH_QUESTION, question.INLINE_FORGOT_HIGH_QUESTION, data),
		m.Row(m.Data(label, question.INLINE_BTN_REPEAT_QUESTION_AFTER_POLL_HIGH, data), m.Data(question.INLINE_NAME_DELETE, question.INLINE_BTN_DELETE_QUESTION_AFTER_POLL_HIGH, data)),
	)

	return m
}

func ratingRow(easy, hard, data string) telebot.Row {
	return telebot.Row{
		{Text: question.MSG_REMEMBER, Unique: easy, Data: data, Style: telebot.ButtonStyleSuccess},
		{Text: question.MSG_FORGOT, Unique: hard, Data: data, Style: telebot.ButtonStyleDanger},
	}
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

			err = a.editReview(ctx, c, id, card, owner, show)
			if errors.Is(err, telebot.ErrMessageNotModified) {
				return c.Respond()
			}

			return err
		})
	}
}

func (a Review) editReview(ctx context.Context, c telebot.Context, id learner.ID, card ports.Card, owner string, show bool) error {
	buttons := reviewButtons(card, owner, show)
	cb := c.Callback()
	if cb == nil || cb.Message == nil || cb.Message.Chat == nil ||
		cb.Message.Chat.Type != telebot.ChatPrivate || cb.Message.Chat.ID != int64(id) || cb.Message.ID <= 0 {
		return c.Edit(reviewText(card, show), telebot.ModeHTML, buttons)
	}

	questionVoice := questionVoiceFrom(cb.Message)
	var answerVoice *telebot.Voice
	var unavailable bool
	if show {
		data, err := a.speech.audio.Prepare(ctx, card, ports.AnswerAudio)
		if ctx.Err() != nil {
			return ctx.Err()
		}

		answerVoice, unavailable = voiceFromBytes(data), err != nil
	}

	if questionVoice != nil || answerVoice != nil {
		err := a.speech.run(ctx, func(context.Context) error {
			return c.Edit(richReview(card, show, questionVoice, answerVoice, unavailable), buttons)
		})
		if errors.Is(err, telebot.ErrMessageNotModified) || !richReviewRejected(err) || ctx.Err() != nil {
			return err
		}

		unavailable = true
	}

	return c.Edit(reviewTextWithAudioStatus(card, show, unavailable), telebot.ModeHTML, buttons)
}

func (a Review) Rate(correct bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		var nextCard bool
		err := a.cardAction(c, func(ctx context.Context, id learner.ID, questionID int64, owner string) error {
			state, err := a.service.Rate(ctx, id, ports.Rating{QuestionID: questionID, Correct: correct, Owner: owner, Event: reviewEvent(c)})
			if err != nil {
				return err
			}

			text := "Сложно · оценка сохранена"
			style := telebot.ButtonStyleDanger
			if correct {
				text = "Легко · повтор через " + question.TimeLeft(time.Until(state.Next))
				style = telebot.ButtonStyleSuccess
			}

			questionKey := strconv.FormatInt(questionID, 10)
			m := &telebot.ReplyMarkup{}
			m.Inline(m.Row(telebot.Btn{Text: text, Data: questionKey, Style: style}),
				m.Row(m.Data(question.BtnEdit, question.INLINE_EDIT_QUESTION, questionKey)))
			if err = c.Edit(m); err != nil && !errors.Is(err, telebot.ErrMessageNotModified) {
				return err
			}

			nextCard = owner != ""
			return nil
		})
		if err != nil || !nextCard {
			return err
		}

		_, err = a.dispatch.SendDue(getContext(c), learner.ID(c.Sender().ID))
		if errors.Is(err, study.ErrCardPending) {
			return nil
		}
		return err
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
	id := learner.ID(c.Sender().ID)
	var (
		sent bool
		next time.Time
	)

	err := a.observe(getContext(c), func(ctx context.Context) error {
		var err error
		sent, err = a.dispatch.SendNext(ctx, id)
		if err != nil || sent {
			return err
		}
		next, err = a.service.Nearest(ctx, id)
		return err
	})

	switch {
	case sent:
		return nil
	case errors.Is(err, study.ErrCardPending):
		return nil
	case err != nil:
		return c.Send("Не удалось получить вопрос для повторения. Попробуйте ещё раз.")
	case next.IsZero():
		return c.Send("📚 <b>Повторять пока нечего</b>\n\nДобавьте вопрос или возобновите повторение в разделе «Мои вопросы».", telebot.ModeHTML)
	default:
		text := fmt.Sprintf("⏳ <b>Следующий вопрос будет через %s</b>", question.TimeLeft(max(0, time.Until(next))))
		return c.Send(text, telebot.ModeHTML)
	}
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
		message := "Не получилось обновить карточку. Попробуйте ещё раз."
		if errors.Is(err, study.ErrStale) {
			message = "Эта карточка больше не ждёт оценки."
		}

		return c.Respond(&telebot.CallbackResponse{Text: message})
	}

	return nil
}
