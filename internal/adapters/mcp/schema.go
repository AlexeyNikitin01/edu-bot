package mcp

import (
	"bot/internal/ports"

	"github.com/google/jsonschema-go/jsonschema"
)

const (
	defaultPageSize = 25
	maxPageSize     = 100
	maxBatchSize    = 100
)

type CardOperation uint8

const (
	CreateCard CardOperation = iota + 1
	GetCard
	ListCards
	UpdateCard
	PutCard
	DeleteCard
	UpdateCards
	PutCards
	CreateTag
)

func (op CardOperation) readOnly() bool { return op == GetCard || op == ListCards }

func (op CardOperation) schemas() (input, output *jsonschema.Schema) {
	id := &jsonschema.Schema{Type: "string", Pattern: "^[1-9][0-9]{0,18}$"}
	key := &jsonschema.Schema{Type: "string", Pattern: ports.QuestionClientKeyPattern}
	text := &jsonschema.Schema{Type: "string", MinLength: new(1)}
	correct := &jsonschema.Schema{Type: "boolean"}
	answer := object(map[string]*jsonschema.Schema{"id": id, "text": text, "correct": correct}, "text", "correct")
	newAnswer := object(map[string]*jsonschema.Schema{"text": text, "correct": correct}, "text", "correct")
	savedAnswer := object(answer.Properties, "id", "text", "correct")
	answers := &jsonschema.Schema{Type: "array", Items: answer, MinItems: new(1)}
	newAnswers := &jsonschema.Schema{Type: "array", Items: newAnswer, MinItems: new(1)}
	card := object(map[string]*jsonschema.Schema{
		"id": id, "kind": {Type: "string", Enum: []any{"question", "task"}},
		"text": text, "tagId": id, "answers": {Type: "array", Items: savedAnswer},
	}, "id", "kind", "text", "tagId", "answers")
	oneCard := object(map[string]*jsonschema.Schema{"card": card}, "card")
	manyCards := &jsonschema.Schema{Type: "array", Items: card}
	resultList := object(map[string]*jsonschema.Schema{"items": manyCards}, "items")

	switch op {
	case CreateCard:
		input = object(map[string]*jsonschema.Schema{"text": text, "tagId": id, "answers": newAnswers}, "text", "tagId", "answers")
		output = oneCard
	case CreateTag:
		firstQuestion := object(map[string]*jsonschema.Schema{"text": text, "answers": newAnswers}, "text", "answers")
		input = object(map[string]*jsonschema.Schema{"name": text, "question": firstQuestion}, "name", "question")
		tag := object(map[string]*jsonschema.Schema{"id": id, "name": text}, "id", "name")
		output = object(map[string]*jsonschema.Schema{"tag": tag, "card": card}, "tag", "card")
	case GetCard:
		input = selectorSchema(map[string]*jsonschema.Schema{"id": id, "key": key}, nil)
		output = oneCard
	case ListCards:
		input = object(map[string]*jsonschema.Schema{
			"tagId": id, "afterId": id, "limit": {Type: "integer", Minimum: new(1.0), Maximum: new(float64(maxPageSize)), Default: []byte("25")},
		})
		output = object(map[string]*jsonschema.Schema{"items": manyCards, "nextAfterId": id}, "items")
	case UpdateCard, UpdateCards:
		patch := object(map[string]*jsonschema.Schema{"text": text, "tagId": id, "answers": answers})
		patch.MinProperties = new(1)
		item := object(map[string]*jsonschema.Schema{"id": id, "patch": patch}, "id", "patch")
		input, output = item, oneCard

		if op == UpdateCards {
			input, output = batchSchema(item), resultList
		}
	case PutCard, PutCards:
		item := selectorSchema(map[string]*jsonschema.Schema{
			"id": id, "key": key, "text": text, "tagId": id, "answers": answers,
		}, []string{"text", "tagId", "answers"})
		input, output = item, oneCard

		if op == PutCards {
			input, output = batchSchema(item), resultList
		}
	case DeleteCard:
		input = object(map[string]*jsonschema.Schema{"id": id}, "id")
		output = object(map[string]*jsonschema.Schema{"id": id, "deleted": {Const: new(any(true))}}, "id", "deleted")
	default:
		return nil, nil
	}

	return input, &jsonschema.Schema{Type: "object", OneOf: []*jsonschema.Schema{output, errorSchema()}}
}

func object(properties map[string]*jsonschema.Schema, required ...string) *jsonschema.Schema {
	fields := make(map[string]*jsonschema.Schema, len(properties))
	for name, schema := range properties {
		field := *schema
		fields[name] = &field
	}

	return &jsonschema.Schema{
		Type: "object", Properties: fields, Required: required,
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
	}
}

func selectorSchema(properties map[string]*jsonschema.Schema, required []string) *jsonschema.Schema {
	schema := object(properties, required...)
	schema.OneOf = []*jsonschema.Schema{{Required: []string{"id"}}, {Required: []string{"key"}}}

	return schema
}

func batchSchema(item *jsonschema.Schema) *jsonschema.Schema {
	return object(map[string]*jsonschema.Schema{"items": {Type: "array", Items: item, MaxItems: new(maxBatchSize)}}, "items")
}
