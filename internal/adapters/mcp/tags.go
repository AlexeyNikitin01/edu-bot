package mcp

import (
	"context"
	"strconv"
	"strings"

	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

type tagCreator interface {
	CreateWithTag(context.Context, ports.CRUDScope, string, question.State) (tag.TopicState, question.State, error)
}

type tagCreateInput struct {
	Name     string      `json:"name"`
	Question CreateInput `json:"question"`
}

func (input tagCreateInput) validate() error {
	if strings.TrimSpace(input.Name) == "" {
		return ports.ErrCRUDInvalid
	}

	return input.Question.validate()
}

type tagResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type tagCreateResult struct {
	Tag  tagResult `json:"tag"`
	Card Card      `json:"card"`
}

func RegisterTagTools(server *Server, creator tagCreator) error {
	return RegisterCardTool(server, CreateTag, "tags_create", "Создать новый тег вместе с его первым вопросом. Если имя занято, операция завершится конфликтом.", func(ctx context.Context, scope ports.CRUDScope, input tagCreateInput) (any, error) {
		topic, card, err := creator.CreateWithTag(ctx, scope, input.Name, input.Question.State(question.Card))
		if err != nil {
			return nil, err
		}

		return tagCreateResult{
			Tag:  tagResult{ID: strconv.FormatInt(topic.ID, 10), Name: topic.Name},
			Card: CardFromState(card),
		}, nil
	})
}
