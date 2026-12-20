package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"bot/internal/adapters/telegram/question"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

const (
	browseStart          = "browse_start"
	browseAction         = "browse"
	browseQuestionAction = "bq"
	practiceCard         = "practice_card"
	browseTTL            = 20 * time.Minute
)

var searchCharacter = regexp.MustCompile(`[\pL\pN]`)

type browseState struct {
	filter   ports.BrowseFilter
	token    uint64
	touched  time.Time
	waiting  bool
	practice bool
}

type browseSessions struct {
	mu     sync.Mutex
	next   uint64
	states map[learner.ID]browseState
}

func (s *browseSessions) start(id learner.ID, state browseState) browseState {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for id, state := range s.states {
		if now.Sub(state.touched) > browseTTL {
			delete(s.states, id)
		}
	}
	s.next++
	state.token, state.touched = s.next, now
	s.states[id] = state
	return state
}

func (s *browseSessions) update(id learner.ID, token uint64, change func(*browseState) bool) (browseState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, ok := s.states[id]
	now := time.Now()
	if !ok || (token != 0 && state.token != token) || now.Sub(state.touched) > browseTTL || !change(&state) {
		return browseState{}, false
	}
	state.touched = now
	s.states[id] = state
	return state, true
}

func (a Catalog) startBrowse(c telebot.Context, state browseState) error {
	state = a.browse.start(learner.ID(c.Sender().ID), state)
	return a.renderBrowse(c, state, 0)
}

func (a Catalog) searchCommand(c telebot.Context) error {
	query := strings.TrimSpace(c.Message().Payload)
	if query == "" {
		return a.startBrowse(c, browseState{filter: ports.BrowseFilter{Kind: ports.BrowseTags}})
	}
	if !validSearch(query) {
		return c.Send("Введите запрос до 100 символов, содержащий буквы или цифры.")
	}
	return a.startBrowse(c, browseState{filter: ports.BrowseFilter{Kind: ports.BrowseQuestions, Query: query}})
}

func (a Catalog) stopBrowseInput(c telebot.Context) {
	a.browse.update(learner.ID(c.Sender().ID), 0, func(state *browseState) bool {
		state.waiting = false
		return true
	})
}

func (a Catalog) browseFromButton(c telebot.Context) error {
	kind, err := strconv.Atoi(c.Data())
	if err != nil || kind < 0 || kind > int(ports.BrowseTaskTags) {
		return c.Respond()
	}
	return a.startBrowse(c, browseState{filter: ports.BrowseFilter{Kind: ports.BrowseKind(kind)}})
}

func (a Catalog) handleBrowse(c telebot.Context) error {
	tokenText, action, found := strings.Cut(c.Data(), ":")
	token, err := strconv.ParseUint(tokenText, 10, 64)
	if !found || err != nil || token == 0 {
		return c.Respond()
	}

	if action == "search" {
		if draft, found, err := a.Draft(c); err != nil {
			return err
		} else if found && draft.Step > 0 {
			return c.Respond(&telebot.CallbackResponse{Text: "Завершите черновик или отправьте /cancel."})
		}
	}

	var page int
	state, ok := a.browse.update(learner.ID(c.Sender().ID), token, func(state *browseState) bool {
		switch action {
		case "search":
			state.waiting = true
			return true
		case "reset":
			state.filter = ports.BrowseFilter{Kind: state.filter.Kind}
		case "date":
			switch state.filter.CreatedDays {
			case 0:
				state.filter.CreatedDays = 7
			case 7:
				state.filter.CreatedDays = 30
			default:
				state.filter.CreatedDays = 0
			}
		case "pause":
			state.filter.Pause = (state.filter.Pause + 1) % 3
			if state.filter.Pause == 2 {
				state.filter.Due = 0
			}
		case "due":
			state.filter.Due = (state.filter.Due + 1) % 3
			if state.filter.Due != 0 && state.filter.Pause == 2 {
				state.filter.Pause = 0
			}
		default:
			key, value, found := strings.Cut(action, "=")
			if !found {
				return false
			}
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 0 {
				return false
			}
			switch key {
			case "p":
				page = int(n)
			case "k":
				if n > int64(ports.BrowseTaskTags) {
					return false
				}
				state.filter.Kind, state.filter.TagID = ports.BrowseKind(n), 0
			case "t":
				if n == 0 {
					return false
				}
				if state.filter.Kind == ports.BrowseTaskTags {
					state.filter.Kind = ports.BrowseTasks
				} else if state.filter.Kind == ports.BrowseTags {
					state.filter.Kind = ports.BrowseQuestions
				} else {
					return false
				}
				state.filter.TagID, state.filter.Query = n, ""
			default:
				return false
			}
		}
		state.waiting = false
		return true
	})
	if !ok {
		return c.Respond(&telebot.CallbackResponse{Text: "Список устарел. Откройте «Поиск» снова."})
	}
	if state.waiting {
		if err := c.Respond(); err != nil {
			return err
		}
		return c.Send("Введите слово или фразу для поиска. Можно с опечаткой.")
	}
	return a.renderBrowse(c, state, page)
}

func (a Catalog) browseText(c telebot.Context) (bool, error) {
	text := strings.TrimSpace(c.Text())
	valid := validSearch(text)
	state, waiting := a.browse.update(learner.ID(c.Sender().ID), 0, func(state *browseState) bool {
		if !state.waiting {
			return false
		}
		if valid {
			state.filter.Query, state.waiting = text, false
		}
		return true
	})
	if !waiting {
		return false, nil
	}
	if !valid {
		return true, c.Send("Введите запрос до 100 символов, содержащий буквы или цифры.")
	}
	return true, a.renderBrowse(c, state, 0)
}

func validSearch(text string) bool {
	return utf8.RuneCountInString(text) <= 100 && searchCharacter.MatchString(text)
}

func (a Catalog) changeBrowseQuestion(c telebot.Context) error {
	parts := strings.Split(c.Data(), ":")
	if len(parts) != 4 || (parts[3] != "t" && parts[3] != "d") {
		return c.Respond()
	}
	token, tokenErr := strconv.ParseUint(parts[0], 10, 64)
	index, indexErr := strconv.Atoi(parts[1])
	questionID, idErr := strconv.ParseInt(parts[2], 10, 64)
	if tokenErr != nil || token == 0 || indexErr != nil || index < 0 || idErr != nil || questionID <= 0 {
		return c.Respond()
	}
	id := learner.ID(c.Sender().ID)
	state, ok := a.browse.update(id, token, func(state *browseState) bool {
		if state.filter.Kind != ports.BrowseQuestions {
			return false
		}
		state.waiting = false
		return true
	})
	if !ok {
		return c.Respond(&telebot.CallbackResponse{Text: "Список устарел. Откройте «Поиск» снова."})
	}
	return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
		change := a.manage.Toggle
		if parts[3] == "d" {
			change = a.manage.Delete
		}
		if err := change(ctx, id, questionID); err != nil {
			return err
		}
		return a.showBrowse(ctx, c, id, state, index)
	})
}

func (a Catalog) renderBrowse(c telebot.Context, state browseState, index int) error {
	return a.manageAction(c, func(ctx context.Context, id learner.ID) error {
		return a.showBrowse(ctx, c, id, state, index)
	})
}

func (a Catalog) showBrowse(ctx context.Context, c telebot.Context, id learner.ID, state browseState, index int) error {
	filter := state.filter
	page, err := a.manage.Browse(ctx, id, filter, index)
	if err != nil {
		return err
	}

	kindNames := [...]string{"Теги", "Вопросы", "Задачи", "Теги задач"}
	title := "🔎 <b>" + kindNames[filter.Kind] + "</b>"
	if filter.TagID > 0 {
		topic, err := a.manage.Tag(ctx, id, filter.TagID)
		if err != nil {
			return err
		}
		title += " · " + html.EscapeString(messageExcerpt(topic.Name, 250))
	}
	if filter.Query != "" {
		title += "\nЗапрос: " + html.EscapeString(filter.Query)
	}
	if page.Total == 0 {
		title += "\n\nНичего не найдено."
	} else {
		title += fmt.Sprintf("\n<i>Страница %d из %d · Найдено: %d</i>", page.Index+1, page.Pages(), page.Total)
	}

	m := &telebot.ReplyMarkup{}
	wire := func(action string) string { return strconv.FormatUint(state.token, 10) + ":" + action }
	control := func(text, action string) telebot.Btn { return m.Data(text, browseAction, wire(action)) }
	var rows []telebot.Row
	var titles []string
	for i, item := range page.Entries {
		position := page.Index*page.Size + i
		key := strconv.FormatInt(item.ID, 10)
		switch filter.Kind {
		case ports.BrowseTags, ports.BrowseTaskTags:
			action, data := browseAction, wire("t="+key)
			if filter.Kind == ports.BrowseTaskTags && state.practice {
				action, data = PracticeTopic, key
			}

			rows = append(rows, m.Row(listTitleButton(item.Title, action, data, position)))
		case ports.BrowseQuestions:
			action := fmt.Sprintf("%d:%d:%s:", state.token, page.Index, key)
			titles = append(titles, item.Title)
			rows = append(rows, m.Row(listTitleButton(fmt.Sprintf("Вопрос %d", i+1), question.INLINE_EDIT_QUESTION, key, position),
				m.Data(repeatIcon(item.Active), browseQuestionAction, action+"t"),
				m.Data(deleteIcon, browseQuestionAction, action+"d")))
		case ports.BrowseTasks:
			rows = append(rows, m.Row(listTitleButton(item.Title, practiceCard, key, position)),
				m.Row(m.Data(question.BtnEdit, question.INLINE_EDIT_QUESTION, key)))
		}
	}
	var previous, next telebot.Btn
	if page.Index > 0 {
		previous = control("← Назад", fmt.Sprintf("p=%d", page.Index-1))
	}
	if page.Index+1 < page.Pages() {
		next = control("Дальше →", fmt.Sprintf("p=%d", page.Index+1))
	}
	var back telebot.Btn
	if filter.TagID > 0 {
		back = control(question.MSG_BACK_TAGS, "k=0")
		if filter.Kind == ports.BrowseTasks {
			back = control(question.MSG_BACK_TAGS, "k=3")
		}
	}
	rows = append(rows, navigationRow(back, previous, control(searchIcon, "search"), next))
	date := "Дата: любая"
	if filter.CreatedDays > 0 {
		date = fmt.Sprintf("Дата: %d дн.", filter.CreatedDays)
	}
	pause := [...]string{"Все статусы", "Активные", "На паузе"}
	due := [...]string{"Срок: любой", "Готовые", "Позже"}
	rows = append(rows, m.Row(control(date, "date"), control(pause[filter.Pause], "pause"), control(due[filter.Due], "due")),
		m.Row(control("Теги", "k=0"), control("Вопросы", "k=1"), control("Задачи", "k=2")),
		m.Row(control("Теги задач", "k=3"), control("Сбросить", "reset")))
	m.Inline(rows...)
	title = questionListText(title, titles)
	if c.Callback() != nil {
		err := c.Edit(title, telebot.ModeHTML, m)
		if errors.Is(err, telebot.ErrMessageNotModified) {
			return c.Respond()
		}
		return err
	}
	return c.Send(title, telebot.ModeHTML, m)
}
