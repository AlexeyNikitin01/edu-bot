package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"bot/internal/adapters/telegram/menu"
	"bot/internal/adapters/telegram/question"
	"bot/internal/adapters/telegram/tags"
	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	domainquestion "bot/internal/domain/question"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

const (
	SelectTagID = "select_tag_id"
	DeleteTagID = "delete_tag_id"
	tagAudioID  = "tag_audio"
)

func (a *Catalog) WithManagement(manage catalog.Management, observe func(context.Context, func(context.Context) error) error) {
	a.manage = &manage
	a.manageObserve = observe
	a.showTags = a.PickTags
}

func (a Catalog) manageAction(c telebot.Context, action func(context.Context, learner.ID) error) error {
	err := a.manageObserve(getContext(c), func(ctx context.Context) error {
		return action(ctx, learner.ID(c.Sender().ID))
	})
	if err == nil {
		return nil
	}

	message := "Не получилось изменить каталог. Попробуйте ещё раз."

	switch {
	case errors.Is(err, domainquestion.ErrTextTooLong):
		message = domainquestion.ErrTextTooLong.Error() + " Отправьте сокращённый текст."
	case errors.Is(err, ports.ErrMissing):
		message = "Этот вопрос или тег больше недоступен. Откройте «Мои вопросы»."
	case errors.Is(err, catalog.ErrNoDraft):
		message = "Черновик больше недоступен. Начните редактирование заново."
	case errors.Is(err, catalog.ErrWrongStep):
		message = "Завершите текущий черновик или отправьте /cancel."
	case errors.Is(err, catalog.ErrEmptyInput):
		message = "Отправьте новое значение текстом."
	}

	if c.Callback() != nil {
		return c.Respond(&telebot.CallbackResponse{Text: message})
	}

	return c.Send(message)
}

func (a Catalog) TagList(c telebot.Context) error { return a.tagPage(c, 0, false, false) }

func (a Catalog) PickTags(c telebot.Context) error { return a.tagPage(c, 0, true, false) }

func (a Catalog) TagPage(c telebot.Context) error {
	page, _ := strconv.Atoi(c.Data())

	draft, found, err := a.Draft(c)
	if err != nil {
		return err
	}

	pick := found && (!draft.Editing() && draft.Step == ports.TagStep || draft.QuestionIDByTag > 0)

	return a.tagPage(c, max(0, page-1), pick, true)
}

func (a Catalog) tagPage(c telebot.Context, page int, pick, replace bool) error {
	return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
		return a.renderTags(ctx, c, id, page, pick, replace)
	})
}

func (a Catalog) renderTags(ctx context.Context, c telebot.Context, id learner.ID, page int, pick, replace bool) error {
	p, err := a.manage.Tags(ctx, id, page)
	if err != nil {
		return err
	}

	m := &telebot.ReplyMarkup{}

	var rows []telebot.Row

	for i, t := range p.Entries {
		position := p.Index*p.Size + i
		wire := strconv.FormatInt(t.ID, 10)
		if pick {
			rows = append(rows, m.Row(listTitleButton(t.Name, SelectTagID, wire, position)))
			continue
		}

		label := question.BtnPauseRepeat
		if t.Paused {
			label = question.BtnResumeRepeat
		}

		topic := fmt.Sprintf("%d:%d", t.ID, p.Index)
		enabled, err := a.manage.TagAudio(ctx, id, t.ID)
		if errors.Is(err, ports.ErrMissing) {
			continue
		}

		if err != nil {
			return err
		}

		audioLabel, target := "Озвучивание: выкл.", 1
		if enabled {
			audioLabel, target = "Озвучивание: вкл.", 0
		}

		audioWire := fmt.Sprintf("%d:id:%d:0:%d", target, t.ID, p.Index)
		rows = append(rows, m.Row(listTitleButton(t.Name, tags.INLINE_BTN_QUESTION_BY_TAG, "id:"+topic, position),
			m.Data(audioLabel, tagAudioID, audioWire)),
			m.Row(m.Data(question.BtnEdit, tags.INLINE_EDIT_TAG, wire),
				m.Data(label, tags.INLINE_PAUSE_TAG, topic),
				m.Data(question.INLINE_NAME_DELETE, DeleteTagID, topic)))
	}

	if len(rows) == 0 && !pick {
		rows = append(rows, m.Row(m.Data(tags.NO_TAGS_TEXT, tags.INLINE_NO_TAGS)))
	}

	var previous, next, search telebot.Btn
	if p.Index > 0 {
		previous = m.Data(tags.PAGINATION_PREV_TEXT, tags.INLINE_PAGINATION_PREV, strconv.Itoa(p.Index))
	}
	if p.Index+1 < p.Pages() {
		next = m.Data(tags.PAGINATION_NEXT_TEXT, tags.INLINE_PAGINATION_NEXT, strconv.Itoa(p.Index+2))
	}
	if !pick {
		search = m.Data(searchIcon, browseStart, "0")
	}
	if nav := navigationRow(previous, search, next); len(nav) != 0 {
		rows = append(rows, nav)
	}
	m.Inline(rows...)

	text := fmt.Sprintf("📚 <b>%s</b>\n\n<i>"+tags.PAGINATION_INFO_FULL_FORMAT+"</i>", tags.MSG_LIST_TAGS, p.Index+1, p.Pages(), p.Total)
	if pick {
		text = "🏷 <b>Тег вопроса</b>\n\n" + tags.MSG_EDIT_TAG_BY_QUESTION
		if p.Pages() > 1 {
			text += "\n\n" + fmt.Sprintf(tags.PAGINATION_INFO_FULL_FORMAT, p.Index+1, p.Pages(), p.Total)
		}
	} else if p.Total == 0 {
		text = "📚 <b>Мои вопросы</b>\n\nЗдесь появятся теги ваших вопросов."
	} else {
		text += "\n<i>Бот синтезирует голос локально и отправляет запись в Telegram.</i>"
	}

	if replace && c.Callback() != nil {
		return c.Edit(text, telebot.ModeHTML, m)
	}

	return c.Send(text, telebot.ModeHTML, m)
}

func (a Catalog) PickTagID(c telebot.Context) error {
	tagID, err := strconv.ParseInt(c.Data(), 10, 64)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: "Этот тег больше недоступен. Выберите другой или введите новый."})
	}

	t, err := a.manage.Tag(getContext(c), learner.ID(c.Sender().ID), tagID)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: "Этот тег больше недоступен. Выберите другой или введите новый."})
	}

	return a.selectTag(c, t.Name)
}

func (a Catalog) selectTag(c telebot.Context, name string) error {
	if a.manage != nil {
		d, found, err := a.Draft(c)
		if err != nil {
			return err
		}

		if found && d.QuestionIDByTag > 0 {
			return a.editValue(c, name)
		}
	}

	return a.advance(c, name, true)
}

type catalogRoute struct {
	tag           string
	tagID         int64
	page, tagPage int
	question      int64
}

func parseCatalogRoute(value string, open, action bool) (catalogRoute, error) {
	var (
		r   catalogRoute
		err error
	)

	switch {
	case strings.HasPrefix(value, "id:") && !strings.Contains(value, "_"):
		parts := strings.Split(value[3:], ":")
		if open && len(parts) == 2 {
			r.tagID, err = strconv.ParseInt(parts[0], 10, 64)
			r.tagPage, _ = strconv.Atoi(parts[1])
		} else if action && len(parts) == 4 {
			r.question, err = strconv.ParseInt(parts[0], 10, 64)
			r.tagID, _ = strconv.ParseInt(parts[1], 10, 64)
			r.page, _ = strconv.Atoi(parts[2])
			r.tagPage, _ = strconv.Atoi(parts[3])
		} else if !action && len(parts) == 3 {
			r.tagID, err = strconv.ParseInt(parts[0], 10, 64)
			r.page, _ = strconv.Atoi(parts[1])
			r.tagPage, _ = strconv.Atoi(parts[2])
		} else {
			return r, ports.ErrMissing
		}
	case open:
		i := strings.LastIndex(value, "_page_")
		if i < 1 {
			return r, ports.ErrMissing
		}

		r.tag = value[:i]
		r.tagPage, err = strconv.Atoi(value[i+len("_page_"):])
		r.tagPage = max(0, r.tagPage-1)
	case action:
		parts := strings.SplitN(value, "_", 3)
		if len(parts) != 3 {
			return r, ports.ErrMissing
		}

		r.question, err = strconv.ParseInt(parts[0], 10, 64)
		r.page, _ = strconv.Atoi(parts[1])
		r.tag = parts[2]
	default:
		first, rest, found := strings.Cut(value, "_")

		last := strings.LastIndex(rest, "_")
		if !found || last < 1 {
			return r, ports.ErrMissing
		}

		r.page, err = strconv.Atoi(first)
		r.tag = rest[:last]
		r.tagPage, _ = strconv.Atoi(rest[last+1:])
		r.tagPage = max(0, r.tagPage-1)
	}

	if err != nil || r.tagID <= 0 && r.tag == "" || action && r.question <= 0 {
		return r, ports.ErrMissing
	}

	return r, nil
}

func (a Catalog) Questions(open bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
			r, err := parseCatalogRoute(c.Data(), open, false)
			if err != nil {
				return err
			}

			return a.renderQuestions(ctx, c, id, r)
		})
	}
}

func (a Catalog) renderQuestions(ctx context.Context, c telebot.Context, id learner.ID, r catalogRoute) error {
	if r.tagID > 0 {
		topic, err := a.manage.Tag(ctx, id, r.tagID)
		if errors.Is(err, ports.ErrMissing) {
			return a.renderTags(ctx, c, id, r.tagPage, false, true)
		}

		if err != nil {
			return err
		}

		r.tag = topic.Name
	}

	p, err := a.manage.Questions(ctx, id, r.tag, r.page)
	if err != nil {
		return err
	}

	m := &telebot.ReplyMarkup{}

	var rows []telebot.Row

	for i, q := range p.Entries {
		idWire := strconv.FormatInt(q.ID, 10)

		wire := fmt.Sprintf("%d_%d_%s", q.ID, p.Index, r.tag)
		if r.tagID > 0 {
			wire = fmt.Sprintf("id:%d:%d:%d:%d", q.ID, r.tagID, p.Index, r.tagPage)
		}

		rows = append(rows, m.Row(listTitleButton(fmt.Sprintf("Вопрос %d", i+1), question.INLINE_EDIT_QUESTION, idWire, p.Index*p.Size+i),
			m.Data(repeatIcon(q.Active), question.INLINE_BTN_REPEAT_QUESTION, wire),
			m.Data(deleteIcon, question.INLINE_BTN_DELETE_QUESTION, wire)))
	}

	pageButton := func(index int, label, action string) telebot.Btn {
		if index < 0 || index >= p.Pages() {
			return telebot.Btn{}
		}
		wire := fmt.Sprintf("%d_%s_%d", index, r.tag, r.tagPage+1)
		if r.tagID > 0 {
			wire = fmt.Sprintf("id:%d:%d:%d", r.tagID, index, r.tagPage)
		}
		return m.Data(label, action, wire)
	}
	rows = append(rows, navigationRow(
		m.Data(question.MSG_BACK_TAGS, tags.INLINE_BACK_TAGS, strconv.Itoa(r.tagPage+1)),
		pageButton(p.Index-1, tags.PAGINATION_PREV_TEXT, question.INLINE_BTN_QUESTION_PAGE+"_prev"),
		m.Data(searchIcon, browseStart, "1"),
		pageButton(p.Index+1, tags.PAGINATION_NEXT_TEXT, question.INLINE_BTN_QUESTION_PAGE+"_next"),
	))
	m.Inline(rows...)

	if p.Total == 0 {
		return c.Edit(fmt.Sprintf("📚 <b>%s</b>\n\nВ этом теге пока нет вопросов.", html.EscapeString(r.tag)), telebot.ModeHTML, m)
	}

	titles := make([]string, 0, len(p.Entries))
	for _, q := range p.Entries {
		titles = append(titles, q.Text)
	}

	heading := fmt.Sprintf("📚 <b>%s</b>\n<i>Страница %d из %d</i>", html.EscapeString(messageExcerpt(r.tag, 250)), p.Index+1, p.Pages())
	return c.Edit(questionListText(heading, titles), telebot.ModeHTML, m)
}

func (a Catalog) ToggleTagAudio(c telebot.Context) error {
	return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
		target, data, _ := strings.Cut(c.Data(), ":")

		r, err := parseCatalogRoute(data, false, false)
		if err != nil || r.tagID <= 0 || (target != "0" && target != "1") {
			return ports.ErrMissing
		}

		if err := a.manage.SetTagAudio(ctx, id, r.tagID, target == "1"); err != nil {
			return err
		}

		if err := a.renderTags(ctx, c, id, r.tagPage, false, true); err != nil && !errors.Is(err, telebot.ErrMessageNotModified) {
			return err
		}

		return c.Respond()
	})
}

func (a Catalog) QuestionAction(remove bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
			r, err := parseCatalogRoute(c.Data(), false, true)
			if err != nil {
				return err
			}

			if remove {
				err = a.manage.Delete(ctx, id, r.question)
			} else {
				err = a.manage.Toggle(ctx, id, r.question)
			}

			if err != nil {
				return err
			}

			return a.renderQuestions(ctx, c, id, r)
		})
	}
}

func (a Catalog) TagAction(remove, addressedByID bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
			input, page := c.Data(), 0
			if c.Message() != nil {
				page = max(0, tags.ExtractCurrentPage(c.Message().Text)-1)
			}

			if remove && !addressedByID {
				if err := a.manage.DeleteTagQuestions(ctx, id, input); err != nil {
					return err
				}
			} else {
				value, current, _ := strings.Cut(input, ":")

				tagID, err := strconv.ParseInt(value, 10, 64)
				if err != nil {
					return ports.ErrMissing
				}

				if current != "" {
					page, _ = strconv.Atoi(current)
				}

				if remove {
					t, err := a.manage.Tag(ctx, id, tagID)
					if err != nil {
						return err
					}

					if err = a.manage.DeleteTagQuestions(ctx, id, t.Name); err != nil {
						return err
					}
				} else if err = a.manage.Pause(ctx, id, tagID); err != nil {
					return err
				}
			}

			return a.renderTags(ctx, c, id, page, false, true)
		})
	}
}

func (a Catalog) EditMenu(c telebot.Context) error {
	return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
		qid, err := strconv.ParseInt(c.Data(), 10, 64)
		if err != nil {
			return ports.ErrMissing
		}

		q, err := a.manage.Question(ctx, id, qid)
		if err != nil {
			return err
		}

		m := &telebot.ReplyMarkup{}

		rows := []telebot.Row{m.Row(m.Data("Текст вопроса", question.INLINE_EDIT_NAME_QUESTION, c.Data())),
			m.Row(m.Data("Тег: "+q.Tag, question.INLINE_EDIT_NAME_TAG_QUESTION, c.Data()))}
		for _, answer := range q.State.Answers {
			if !answer.Deleted {
				rows = append(rows, m.Row(m.Data("Ответ: "+answer.Text, question.INLINE_EDIT_ANSWER_QUESTION, strconv.FormatInt(answer.ID, 10))))
			}
		}

		m.Inline(rows...)

		text := "✏️ <b>Редактирование карточки</b>\n\n" + html.EscapeString(messageExcerpt(q.State.Text, 3900))
		return c.Send(text, telebot.ModeHTML, m)
	})
}

func (a Catalog) BeginEdit(field catalog.EditField) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
			target, err := strconv.ParseInt(c.Data(), 10, 64)
			if err != nil {
				return ports.ErrMissing
			}

			if err = a.manage.BeginEdit(ctx, id, field, target); err != nil {
				return err
			}

			if field == catalog.QuestionTag {
				return a.renderTags(ctx, c, id, 0, true, false)
			}

			return showEditPrompt(c, target, "")
		})
	}
}

func (a Catalog) EditText(c telebot.Context) error { return a.editValue(c, c.Text()) }

func (a Catalog) editValue(c telebot.Context, value string) error {
	return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
		field, err := a.manage.Edit(ctx, id, value)
		if err != nil {
			return err
		}

		message := map[catalog.EditField]string{catalog.TagName: question.MSG_SUCCESS_UPDATE_TAG, catalog.QuestionTitle: question.MSG_SUCCESS_UPDATE_NAME_QUESTION,
			catalog.QuestionTag: question.MSG_SUCCESS_UPDATE_TAG_BY_QUESTION, catalog.AnswerText: question.MSG_SUCCESS_UPDATE_ANSWER}[field]

		return c.Send(message, menu.BtnsMenu())
	})
}

func (a Catalog) CurrentValue(show bool) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
			target, err := strconv.ParseInt(c.Data(), 10, 64)
			if err != nil {
				return ports.ErrMissing
			}

			value, err := a.manage.Value(ctx, id, target)
			if err != nil {
				return err
			}

			if !show {
				value = ""
			}

			return showEditPrompt(c, target, value)
		})
	}
}

func showEditPrompt(c telebot.Context, target int64, value string) error {
	m := &telebot.ReplyMarkup{}
	text := "✏️ <b>Редактирование</b>\n\nОтправьте новое значение.\n\nЧтобы выйти, отправьте /cancel."

	wire := strconv.FormatInt(target, 10)
	if value == "" {
		m.Inline(m.Row(m.Data("Показать текущее значение", question.INLINE_SHOW_CURRENT_VALUE, wire)))
	} else {
		text += "\n\n<b>Текущее значение</b>\n<code>" + html.EscapeString(messageExcerpt(value, 3800)) + "</code>"

		m.Inline(m.Row(m.Data("Скрыть текущее значение", question.INLINE_COLLAPSE_VALUE, wire)))
	}

	if c.Callback() != nil {
		return c.Edit(text, telebot.ModeHTML, m)
	}

	return c.Send(text, telebot.ModeHTML, m)
}
