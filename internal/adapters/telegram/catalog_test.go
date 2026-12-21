package telegram

import (
	"context"
	"strings"
	"testing"

	"bot/internal/adapters/telegram/tags"
	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/domain/tag"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

func TestCatalogCallbacks(t *testing.T) {
	for _, tt := range []struct {
		name, input  string
		open, action bool
		want         catalogRoute
	}{
		{"старое открытие с подчёркиванием", "go_basics_page_2", true, false, catalogRoute{tag: "go_basics", tagPage: 1}},
		{"старая пагинация с подчёркиванием", "1_go_basics_2", false, false, catalogRoute{tag: "go_basics", page: 1, tagPage: 1}},
		{"старое удаление", "7_1_go_basics", false, true, catalogRoute{tag: "go_basics", page: 1, question: 7}},
		{"новый переход", "id:101:2:1", false, false, catalogRoute{tagID: 101, page: 2, tagPage: 1}},
		{"новое удаление", "id:7:101:2:1", false, true, catalogRoute{tagID: 101, page: 2, tagPage: 1, question: 7}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCatalogRoute(tt.input, tt.open, tt.action)
			if err != nil || got != tt.want {
				t.Fatalf("маршрут %+v, ошибка %v", got, err)
			}
		})
	}
}

type catalogAudioRepository struct {
	ports.CatalogRead
	enabled bool
	missing bool
}

func (r *catalogAudioRepository) Tags(_ context.Context, _ learner.ID, page int) (ports.Page[tag.TopicState], error) {
	return ports.Page[tag.TopicState]{Entries: []tag.TopicState{{ID: 7, Name: "eng"}}, Index: page, Size: 1, Total: 3}, nil
}

func (r *catalogAudioRepository) TagAudio(context.Context, learner.ID, int64) (bool, error) {
	return r.enabled, nil
}

func (r *catalogAudioRepository) SetTagAudio(_ context.Context, id learner.ID, tagID int64, enabled bool) error {
	if r.missing || id != 42 || tagID != 7 {
		return ports.ErrMissing
	}

	r.enabled = enabled

	return nil
}

type catalogAudioContext struct {
	reviewAudioContext
	data string
	menu *telebot.ReplyMarkup
	note string
}

func (c *catalogAudioContext) Data() string { return c.data }
func (c *catalogAudioContext) Send(value any, opts ...any) error {
	return c.Edit(value, opts...)
}

func (c *catalogAudioContext) Edit(value any, opts ...any) error {
	for _, opt := range opts {
		if menu, ok := opt.(*telebot.ReplyMarkup); ok {
			c.menu = menu
		}
	}

	return c.reviewAudioContext.Edit(value, opts...)
}

func (c *catalogAudioContext) Respond(response ...*telebot.CallbackResponse) error {
	if len(response) != 0 {
		c.note = response[0].Text
	}

	return nil
}

func TestCatalogTagAudio(t *testing.T) {
	for _, tt := range []struct {
		name        string
		data        string
		show        bool
		start, want bool
		missing     bool
		editErr     error
		page        string
	}{
		{"начальное меню", "", true, false, false, false, nil, "0"},
		{"включение на второй странице", "1:id:7:0:1", false, false, true, false, nil, "1"},
		{"выключение", "0:id:7:0:0", false, true, false, false, nil, "0"},
		{"повторное выключение", "0:id:7:0:0", false, false, false, false, telebot.ErrMessageNotModified, "0"},
		{"старая кнопка в карточках", "1:id:7:2:1", false, false, true, false, nil, "1"},
		{"тег больше недоступен", "1:id:7:0:0", false, false, false, true, nil, "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &catalogAudioRepository{enabled: tt.start, missing: tt.missing}
			a := Catalog{}
			a.WithManagement(catalog.NewManagement(repo, nil, nil).WithTagAudio(repo),
				func(ctx context.Context, call func(context.Context) error) error { return call(ctx) })

			c := &catalogAudioContext{data: tt.data, reviewAudioContext: reviewAudioContext{
				editErr: tt.editErr, cb: &telebot.Callback{Sender: &telebot.User{ID: 42}},
			}}

			action := a.ToggleTagAudio
			if tt.show {
				action = a.TagList
			}

			if err := action(c); err != nil || repo.enabled != tt.want {
				t.Fatalf("настройка: %t, %v", repo.enabled, err)
			}

			if tt.missing {
				if c.menu != nil || !strings.Contains(c.note, "больше недоступен") {
					t.Fatalf("сообщение недоступности: %q", c.note)
				}

				return
			}

			if c.menu == nil || !strings.Contains(c.edited, "синтезирует голос локально") || c.note != "" {
				t.Fatalf("меню: %q, уведомление %q", c.edited, c.note)
			}

			var switches int

			for _, row := range c.menu.InlineKeyboard {
				for _, btn := range row {
					if btn.Unique != tagAudioID {
						continue
					}

					switches++
					want := "1:id:7:0:" + tt.page
					label := "Озвучивание: выкл."

					if tt.want {
						want = "0:id:7:0:" + tt.page
						label = "Озвучивание: вкл."
					}

					if btn.Data != want || btn.Text != label || len(row) != 2 ||
						row[0].Unique != tags.INLINE_BTN_QUESTION_BY_TAG || row[0].Data != "id:7:"+tt.page {
						t.Errorf("строка тега: %+v", row)
					}
				}
			}

			if switches != 1 {
				t.Fatalf("переключателей %d", switches)
			}
		})
	}
}

func TestPickTagsOmitsAudioSwitch(t *testing.T) {
	repo := &catalogAudioRepository{}
	a := Catalog{}
	a.WithManagement(catalog.NewManagement(repo, nil, nil).WithTagAudio(repo),
		func(ctx context.Context, call func(context.Context) error) error { return call(ctx) })
	c := &catalogAudioContext{reviewAudioContext: reviewAudioContext{cb: &telebot.Callback{Sender: &telebot.User{ID: 42}}}}
	if err := a.PickTags(c); err != nil {
		t.Fatal(err)
	}

	if c.menu == nil || len(c.menu.InlineKeyboard) == 0 || len(c.menu.InlineKeyboard[0]) != 1 ||
		c.menu.InlineKeyboard[0][0].Unique != SelectTagID {
		t.Fatalf("меню выбора тега: %+v", c.menu)
	}
}
