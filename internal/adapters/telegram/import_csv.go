package telegram

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/middleware"
	"bot/internal/ports/question"
	"gopkg.in/telebot.v3"
)

var (
	errCSVExtension = errors.New("неверное расширение файла")
	errCSVDownload  = errors.New("не удалось загрузить CSV")
	errCSVEmpty     = errors.New("пустой текст CSV")
)

func openDocument(c telebot.Context) (io.ReadCloser, error) {
	return c.Bot().File(&c.Message().Document.File)
}

func (a Catalog) Import(c telebot.Context) error {
	var result catalog.ImportResult
	document := c.Message().Document
	err := a.importing(middleware.GetContext(c), func(ctx context.Context) error {
		rows, err := a.readCSV(c, document)
		if err != nil {
			return err
		}
		result = a.creation.Import(ctx, learner.ID(c.Sender().ID), rows)
		if len(result.Issues) > 0 {
			return catalog.ErrImportWrite
		}
		return nil
	})
	switch {
	case errors.Is(err, errCSVExtension):
		return c.Send(question.MSG_CSV_INVALID_FILE)
	case errors.Is(err, errCSVDownload):
		return c.Send("❌ Не удалось загрузить CSV.")
	case errors.Is(err, errCSVEmpty):
		return c.Send(question.MSG_CSV_INVALID_FORMAT + "\n\n" + question.MSG_CSV_FORMAT_EXAMPLE)
	case err != nil && !errors.Is(err, catalog.ErrImportWrite):
		message := "❌ Не удалось разобрать CSV. Проверьте разделители и число полей."
		if document == nil {
			message += "\n\n" + question.MSG_CSV_FORMAT_EXAMPLE
		}
		return c.Send(message)
	}
	return c.Send(importMessage(result, document != nil), telebot.ModeHTML)
}

func (a Catalog) readCSV(c telebot.Context, document *telebot.Document) ([][]string, error) {
	if document != nil {
		if !strings.HasSuffix(document.FileName, ".csv") {
			return nil, errCSVExtension
		}
		file, err := a.openFile(c)
		if err != nil {
			return nil, errCSVDownload
		}
		defer file.Close()
		return parseCatalogCSV(file)
	}
	text := strings.TrimSpace(c.Text())
	if text == "" {
		return nil, errCSVEmpty
	}
	return parseCatalogCSV(strings.NewReader(text))
}

func parseCatalogCSV(input io.Reader) ([][]string, error) {
	reader := csv.NewReader(input)
	reader.Comma = ';'
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	return reader.ReadAll()
}

func importMessage(result catalog.ImportResult, file bool) string {
	message := fmt.Sprintf(question.MSG_CSV_SUCCESS_TEMPLATE, result.Saved)
	if len(result.Issues) == 0 {
		return message
	}
	message += fmt.Sprintf(question.MSG_CSV_ERRORS_TEMPLATE, len(result.Issues))
	lines := make([]string, 0, min(5, len(result.Issues)))
	for _, issue := range result.Issues[:min(5, len(result.Issues))] {
		lines = append(lines, fmt.Sprintf("• Строка %d: %s", issue.Line, issue.Reason))
	}
	if len(result.Issues) > 5 {
		message += fmt.Sprintf(question.MSG_CSV_ERRORS_TRUNCATED, len(result.Issues), strings.Join(lines, "\n"))
	} else {
		message += question.MSG_CSV_ERRORS_LIST_HEADER + strings.Join(lines, "\n")
	}
	if result.Saved == 0 {
		message += "\n\n" + question.MSG_CSV_ALL_FAILED
	}
	if !file {
		message += question.MSG_CSV_ADVICE_TEXT
	}
	return message
}
