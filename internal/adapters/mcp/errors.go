package mcp

import (
	"context"
	"encoding/json"
	"errors"

	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"

	"github.com/google/jsonschema-go/jsonschema"
	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
)

var errRateLimited = errors.New("лимит вызовов MCP исчерпан")

type errorDetails struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	ItemIndex *int   `json:"itemIndex,omitempty"`
}

type errorPayload struct {
	Error errorDetails `json:"error"`
}

func errorSchema() *jsonschema.Schema {
	details := object(map[string]*jsonschema.Schema{
		"code":      {Type: "string", Enum: []any{"invalid_argument", "unauthorized", "not_found", "conflict", "rate_limited", "cancelled", "unavailable", "outcome_unknown"}},
		"message":   {Type: "string"},
		"itemIndex": {Type: "integer", Minimum: new(0.0)},
	}, "code", "message")

	return object(map[string]*jsonschema.Schema{"error": details}, "error")
}

func toolFailure(err error, write, batch bool) (*protocol.CallToolResult, error) {
	details := classifyError(err, write)

	var item *ports.CRUDItemError
	if batch && details.Code != "outcome_unknown" && errors.As(err, &item) && item.Index >= 0 && item.Index < maxBatchSize {
		details.ItemIndex = &item.Index
	}

	return toolResult(errorPayload{Error: details}, true)
}

func classifyError(err error, write bool) errorDetails {
	var code, message string

	switch {
	case write && errors.Is(err, ports.ErrSaveUnknown):
		code, message = "outcome_unknown", "Результат записи не подтверждён. Сверьте состояние чтением."
	case errors.Is(err, catalog.ErrMCPUnauthorized):
		code, message = "unauthorized", "Доступ к MCP не подтверждён."
	case errors.Is(err, errRateLimited):
		code, message = "rate_limited", "Слишком много вызовов. Повторите позже."
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		code, message = "cancelled", "Запрос отменён или истёк срок обработки."
	case errors.Is(err, ports.ErrCRUDNotFound), errors.Is(err, ports.ErrMissing), errors.Is(err, ports.ErrNotFound), errors.Is(err, question.ErrDeleted):
		code, message = "not_found", "Запись недоступна."
	case errors.Is(err, ports.ErrCRUDConflict), errors.Is(err, ports.ErrCRUDAmbiguous):
		code, message = "conflict", "Конфликт записи. Проверьте текущее состояние и аргументы."
	case errors.Is(err, question.ErrTextTooLong):
		code, message = "invalid_argument", question.ErrTextTooLong.Error()
	case errors.Is(err, ports.ErrCRUDInvalid), errors.Is(err, ports.ErrCRUDUnsupportedOption), errors.Is(err, question.ErrInvalidQuestion), errors.Is(err, question.ErrAnswerNotFound):
		code, message = "invalid_argument", "Проверьте аргументы и допустимость данных карточки."
	default:
		code, message = "unavailable", "Не удалось выполнить запрос. Повторите после восстановления доступности."
	}

	return errorDetails{Code: code, Message: message}
}

func toolResult(payload any, failed bool) (*protocol.CallToolResult, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("не удалось сформировать ответ MCP")
	}

	return &protocol.CallToolResult{
		StructuredContent: json.RawMessage(raw),
		Content:           []protocol.Content{&protocol.TextContent{Text: string(raw)}},
		IsError:           failed,
	}, nil
}
