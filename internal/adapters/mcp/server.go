package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"bot/internal/adapters/telemetry"
	"bot/internal/ports"

	"github.com/google/jsonschema-go/jsonschema"
	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"
)

const maxFrameSize = 4 * 1024 * 1024
const callTimeout = 15 * time.Second

type Server struct {
	sdk      *protocol.Server
	scope    func(context.Context) (ports.CRUDScope, error)
	limiter  *rate.Limiter
	recorder *telemetry.Recorder
	oauth    *OAuth
}

func (s *Server) WithTelemetry(recorder *telemetry.Recorder) *Server {
	s.recorder = recorder
	return s
}

func NewServer(session Session) *Server {
	return &Server{
		sdk:     protocol.NewServer(&protocol.Implementation{Name: "edu-mcp", Version: "0.1.0"}, nil),
		scope:   session.scope,
		limiter: rate.NewLimiter(20, 20),
	}
}

func (s *Server) Run(ctx context.Context) error {
	return s.sdk.Run(ctx, &protocol.StdioTransport{MaxLineLength: maxFrameSize})
}

func RegisterCardTool[T any](s *Server, op CardOperation, name, description string, call func(context.Context, ports.CRUDScope, T) (any, error)) error {
	input, output := op.schemas()
	if input == nil {
		return errors.New("неизвестный вид операции MCP")
	}

	validator, err := resolveArguments(input)
	if err != nil {
		return errors.New("не удалось загрузить схему аргументов инструмента")
	}

	write := !op.readOnly()
	batch := validator.item != nil

	observe := func(ctx context.Context, call func(context.Context) error) error { return call(ctx) }
	if s.recorder != nil {
		observe = s.recorder.ForMCP(name)
	}

	var meta protocol.Meta
	if s.oauth != nil {
		meta = protocol.Meta{"securitySchemes": []map[string]any{
			{"type": "oauth2", "scopes": []string{ports.MCPOAuthScope}},
		}}
	}

	s.sdk.AddTool(&protocol.Tool{
		Name: name, Description: description, InputSchema: input, OutputSchema: output,
		Meta: meta,
		Annotations: &protocol.ToolAnnotations{
			ReadOnlyHint: op.readOnly(), DestructiveHint: new(write && op != CreateCard && op != CreateTag), OpenWorldHint: new(false),
		},
	}, func(ctx context.Context, request *protocol.CallToolRequest) (*protocol.CallToolResult, error) {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()

		var result any

		err := observe(ctx, func(ctx context.Context) error {
			if s.limiter != nil && !s.limiter.Allow() {
				return errRateLimited
			}

			scope, err := s.scope(ctx)
			if err != nil {
				return err
			}

			var input T
			if err := validator.decode(request.Params.Arguments, &input); err != nil {
				return err
			}

			result, err = call(ctx, scope, input)

			return err
		})
		if err != nil {
			return toolFailure(err, write, batch)
		}

		return toolResult(result, false)
	})

	return nil
}

type argumentValidator struct {
	schema *jsonschema.Resolved
	item   *jsonschema.Resolved
}

func resolveArguments(input *jsonschema.Schema) (argumentValidator, error) {
	schema, err := input.Resolve(nil)
	if err != nil {
		return argumentValidator{}, err
	}

	validator := argumentValidator{schema: schema}
	if items := input.Properties["items"]; items != nil {
		validator.item, err = items.Items.Resolve(nil)
	}

	return validator, err
}

func (v argumentValidator) decode(raw json.RawMessage, target any) error {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ports.ErrCRUDInvalid
	}

	if err := v.schema.Validate(value); err != nil {
		return v.invalid(value)
	}

	if err := decodeInput(raw, target); err != nil {
		var item *ports.CRUDItemError
		if errors.As(err, &item) {
			return &ports.CRUDItemError{Index: item.Index, Err: ports.ErrCRUDInvalid}
		}

		return ports.ErrCRUDInvalid
	}

	return nil
}

func (v argumentValidator) invalid(value any) error {
	if v.item != nil {
		root, _ := value.(map[string]any)
		items, _ := root["items"].([]any)

		if len(items) <= maxBatchSize {
			for i, item := range items {
				if err := v.item.Validate(item); err != nil {
					return &ports.CRUDItemError{Index: i, Err: ports.ErrCRUDInvalid}
				}
			}
		}
	}

	return ports.ErrCRUDInvalid
}
