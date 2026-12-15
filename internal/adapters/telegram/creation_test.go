package telegram

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/ports"

	"gopkg.in/telebot.v3"
)

type catalogContext struct {
	identityContext
	input *telebot.Message
	data  string
}

func (c *catalogContext) Text() string              { return c.input.Text }
func (c *catalogContext) Message() *telebot.Message { return c.input }
func (c *catalogContext) Data() string              { return c.data }
func (c *catalogContext) Delete() error             { return nil }
func (c *catalogContext) Send(what any, _ ...any) error {
	c.message = what.(string)
	return nil
}

type catalogFakeDraft struct {
	value ports.Draft
	found bool
}

func (d *catalogFakeDraft) Get(context.Context, learner.ID) (ports.Draft, bool, error) {
	return d.value, d.found, nil
}
func (d *catalogFakeDraft) Put(_ context.Context, _ learner.ID, value ports.Draft) error {
	d.value, d.found = value, true
	return nil
}
func (d *catalogFakeDraft) Delete(context.Context, learner.ID) error { d.found = false; return nil }

type catalogFakeWriter struct{ rows []question.State }

func (w *catalogFakeWriter) Create(_ context.Context, _ string, build func(int64) (question.State, progress.State, error)) error {
	q, _, err := build(10)
	if err == nil {
		w.rows = append(w.rows, q)
	}

	return err
}

func TestCatalogTransport(t *testing.T) {
	run := func(ctx context.Context, call func(context.Context) error) error { return call(ctx) }

	for _, tt := range []struct {
		name, text string
		file       bool
		writes     int
		want       string
	}{
		{"импорт сообщения", "a;Go;ответ\nb;Go;", false, 1, "Строка 2"},
		{"импорт CSV-файла", "a;Go;ответ", true, 1, "Успешно добавлено: 1"},
		{"ошибка разбора всего содержимого", "a;Go;ответ\nb;Go", true, 0, "разобрать CSV"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			drafts, writer := &catalogFakeDraft{}, &catalogFakeWriter{}
			a := NewCatalog(catalog.NewCreation(drafts, writer, time.Now), nil, run, run)
			a.openFile = func(telebot.Context) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(tt.text)), nil }

			c := &catalogContext{identityContext: identityContext{sender: &telebot.User{ID: 21}}, input: &telebot.Message{Text: tt.text}}
			if tt.file {
				c.input.Document = &telebot.Document{FileName: "input.csv"}
			}

			if err := a.Import(c); err != nil || len(writer.rows) != tt.writes || !strings.Contains(c.message, tt.want) {
				t.Fatalf("записи %v, сообщение %q, ошибка %v", writer.rows, c.message, err)
			}
		})
	}

	t.Run("кнопка тега и отмена", func(t *testing.T) {
		drafts, writer := &catalogFakeDraft{}, &catalogFakeWriter{}
		a := NewCatalog(catalog.NewCreation(drafts, writer, time.Now), func(c telebot.Context) error { return c.Send("список тегов") }, run, run)

		c := &catalogContext{identityContext: identityContext{sender: &telebot.User{ID: 21}}, input: &telebot.Message{}, data: "Go"}
		if err := a.Begin(c); err != nil || c.message != "список тегов" {
			t.Fatalf("начало: %q %v", c.message, err)
		}

		if err := a.SelectTag(c); err != nil || !strings.Contains(c.message, "Вы выбрали: Go") {
			t.Fatalf("тег: %q %v", c.message, err)
		}

		c.input.Text = "/cancel"
		if err := a.Text(c); err != nil || drafts.found || len(writer.rows) > 0 {
			t.Fatalf("отмена: %q %v", c.message, err)
		}
	})
}
