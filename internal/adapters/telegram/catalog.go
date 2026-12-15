package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"bot/internal/adapters/telegram/menu"
	"bot/internal/adapters/telegram/question"
	"bot/internal/adapters/telegram/tags"
	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v3"
)

const (
	SelectTagID = "select_tag_id"
	DeleteTagID = "delete_tag_id"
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

	message := "Не удалось выполнить действие."

	switch {
	case errors.Is(err, ports.ErrMissing):
		message = "Вопрос или тег недоступен."
	case errors.Is(err, catalog.ErrNoDraft):
		message = "Черновик не найден."
	case errors.Is(err, catalog.ErrWrongStep):
		message = "Сначала заверши текущий черновик или отправь /cancel."
	case errors.Is(err, catalog.ErrEmptyInput):
		message = "Введите непустое значение."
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

	for _, t := range p.Entries {
		wire := strconv.FormatInt(t.ID, 10)
		if pick {
			rows = append(rows, m.Row(m.Data(t.Name, SelectTagID, wire)))
			continue
		}

		label := tags.EMOJI_SLEEP
		if t.Paused {
			label = tags.EMOJI_BELL
		}

		topic := fmt.Sprintf("%d:%d", t.ID, p.Index)
		rows = append(rows, m.Row(m.Data(t.Name, tags.INLINE_BTN_QUESTION_BY_TAG, "id:"+topic),
			m.Data(tags.INLINE_NAME_DELETE, DeleteTagID, topic),
			m.Data(tags.EMOJI_EDIT, tags.INLINE_EDIT_TAG, wire),
			m.Data(label, tags.INLINE_PAUSE_TAG, topic)))
	}

	if len(rows) == 0 && !pick {
		rows = append(rows, m.Row(m.Data(tags.NO_TAGS_TEXT, tags.INLINE_NO_TAGS)))
	}

	if p.Pages() > 1 {
		var nav []telebot.Btn
		if p.Index > 0 {
			nav = append(nav, m.Data(tags.PAGINATION_PREV_TEXT, tags.INLINE_PAGINATION_PREV, strconv.Itoa(p.Index)))
		}

		if p.Index+1 < p.Pages() {
			nav = append(nav, m.Data(tags.PAGINATION_NEXT_TEXT, tags.INLINE_PAGINATION_NEXT, strconv.Itoa(p.Index+2)))
		}

		rows = append(rows, m.Row(nav...))
	}

	m.Inline(rows...)

	text := fmt.Sprintf("%s\n\n"+tags.PAGINATION_INFO_FULL_FORMAT, tags.MSG_LIST_TAGS, p.Index+1, p.Pages(), p.Total)
	if pick {
		text = tags.MSG_EDIT_TAG_BY_QUESTION
	}

	if replace && c.Callback() != nil {
		return c.Edit(text, m)
	}

	return c.Send(text, m)
}

func (a Catalog) PickTagID(c telebot.Context) error {
	tagID, err := strconv.ParseInt(c.Data(), 10, 64)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: "Тег недоступен."})
	}

	t, err := a.manage.Tag(getContext(c), learner.ID(c.Sender().ID), tagID)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: "Тег недоступен."})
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

	for _, q := range p.Entries {
		idWire := strconv.FormatInt(q.ID, 10)

		wire := fmt.Sprintf("%d_%d_%s", q.ID, p.Index, r.tag)
		if r.tagID > 0 {
			wire = fmt.Sprintf("id:%d:%d:%d:%d", q.ID, r.tagID, p.Index, r.tagPage)
		}

		label := "🔔"
		if q.Active {
			label = "💤"
		}

		rows = append(rows, m.Row(m.Data(q.Text, question.INLINE_SHOW_ANSWER, idWire+":")),
			m.Row(m.Data(label, question.INLINE_BTN_REPEAT_QUESTION, wire),
				m.Data(question.INLINE_NAME_DELETE, question.INLINE_BTN_DELETE_QUESTION, wire),
				m.Data("✏️", question.INLINE_EDIT_QUESTION, idWire),
				m.Data("⏳"+question.TimeLeft(time.Until(q.Next)), "catalog_time")))
	}

	for _, nav := range []struct {
		index         int
		label, button string
	}{
		{p.Index - 1, tags.PAGINATION_PREV_TEXT, question.INLINE_BTN_QUESTION_PAGE + "_prev"},
		{p.Index + 1, tags.PAGINATION_NEXT_TEXT, question.INLINE_BTN_QUESTION_PAGE + "_next"},
	} {
		if nav.index < 0 || nav.index >= p.Pages() {
			continue
		}

		wire := fmt.Sprintf("%d_%s_%d", nav.index, r.tag, r.tagPage+1)
		if r.tagID > 0 {
			wire = fmt.Sprintf("id:%d:%d:%d", r.tagID, nav.index, r.tagPage)
		}

		rows = append(rows, m.Row(m.Data(nav.label, nav.button, wire)))
	}

	rows = append(rows, m.Row(m.Data(question.MSG_BACK_TAGS, tags.INLINE_BACK_TAGS, strconv.Itoa(r.tagPage+1))))
	m.Inline(rows...)

	if p.Total == 0 {
		return c.Edit(fmt.Sprintf("📭 По тегу %q нет вопросов", r.tag), m)
	}

	return c.Edit(fmt.Sprintf("%s %s (Стр. %d/%d)", r.tag, question.MSG_LIST_QUESTION, p.Index+1, p.Pages()), m)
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

		rows := []telebot.Row{m.Row(m.Data(q.State.Text, question.INLINE_EDIT_NAME_QUESTION, c.Data())),
			m.Row(m.Data("Тег: "+q.Tag, question.INLINE_EDIT_NAME_TAG_QUESTION, c.Data()))}
		for _, answer := range q.State.Answers {
			if !answer.Deleted {
				rows = append(rows, m.Row(m.Data("Ответ: "+answer.Text, question.INLINE_EDIT_ANSWER_QUESTION, strconv.FormatInt(answer.ID, 10))))
			}
		}

		m.Inline(rows...)

		return c.Send("Выберите поле:", m)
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
	text := "Введите новое значение или отправьте /cancel для отмены."

	wire := strconv.FormatInt(target, 10)
	if value == "" {
		m.Inline(m.Row(m.Data("👀 Посмотреть текущее значение", question.INLINE_SHOW_CURRENT_VALUE, wire)))
	} else {
		text += "\n\n<code>" + html.EscapeString(value) + "</code>"

		m.Inline(m.Row(m.Data("📁 Свернуть", question.INLINE_COLLAPSE_VALUE, wire)))
	}

	if c.Callback() != nil {
		return c.Edit(text, telebot.ModeHTML, m)
	}

	return c.Send(text, telebot.ModeHTML, m)
}
