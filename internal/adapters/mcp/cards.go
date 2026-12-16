package mcp

import (
	"context"
	"strconv"

	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

type cardService interface {
	Create(context.Context, ports.CRUDScope, question.State) (question.State, error)
	Get(context.Context, ports.CRUDScope, ports.QuestionCriteria) (question.State, error)
	List(context.Context, ports.CRUDScope, ports.QuestionCriteria, int) ([]question.State, int64, error)
	Update(context.Context, ports.CRUDScope, question.State, ports.QuestionFields) (question.State, error)
	Delete(context.Context, ports.CRUDScope, int64) error
	Put(context.Context, ports.CRUDScope, catalog.CardPut) (question.State, error)
	PutMany(context.Context, ports.CRUDScope, []catalog.CardPut) ([]question.State, error)
	UpdateMany(context.Context, ports.CRUDScope, []catalog.CardPatch) ([]question.State, error)
}

type cardResult struct {
	Card Card `json:"card"`
}

type cardListResult struct {
	Items       []Card `json:"items"`
	NextAfterID string `json:"nextAfterId,omitempty"`
}

type cardDeleteResult struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

func RegisterQuestionTools(server *Server, service cardService) error {
	return registerCardTools(server, service, question.Card, "questions", "вопрос")
}

func RegisterTaskTools(server *Server, service cardService) error {
	return registerCardTools(server, service, question.Task, "tasks", "задачу")
}

func registerCardTools(server *Server, service cardService, kind question.Kind, group, label string) error {
	if err := registerSingleCardTools(server, service, kind, group, label); err != nil {
		return err
	}

	return registerBatchCardTools(server, service, kind, group, label)
}

func registerSingleCardTools(server *Server, service cardService, kind question.Kind, group, label string) error {
	if err := RegisterCardTool(server, CreateCard, group+"_create", "Создать "+label+" в доступном теге.", func(ctx context.Context, scope ports.CRUDScope, input CreateInput) (any, error) {
		state, err := service.Create(ctx, scope, input.State(kind))

		return cardResult{Card: CardFromState(state)}, err
	}); err != nil {
		return err
	}

	if err := RegisterCardTool(server, GetCard, group+"_get", "Получить "+label+" с действующими ответами по ID или UUID.", func(ctx context.Context, scope ports.CRUDScope, input Selector) (any, error) {
		state, err := service.Get(ctx, scope, input.Criteria(kind))

		return cardResult{Card: CardFromState(state)}, err
	}); err != nil {
		return err
	}

	if err := RegisterCardTool(server, ListCards, group+"_all", "Получить страницу карточек. Можно выбрать тег и запросить следующую страницу по nextAfterId.", func(ctx context.Context, scope ports.CRUDScope, input ListInput) (any, error) {
		criteria, page := input.Page(kind)

		states, cursor, err := service.List(ctx, scope, criteria, page.Limit)
		if err != nil {
			return nil, err
		}

		result := cardListResult{Items: cardsFromStates(states)}
		if cursor > 0 {
			result.NextAfterID = strconv.FormatInt(cursor, 10)
		}

		return result, nil
	}); err != nil {
		return err
	}

	if err := RegisterCardTool(server, UpdateCard, group+"_update", "Изменить указанные поля. Поле answers целиком заменяет активный набор ответов.", func(ctx context.Context, scope ports.CRUDScope, input UpdateInput) (any, error) {
		patch, fields := input.State(kind)
		state, err := service.Update(ctx, scope, patch, fields)

		return cardResult{Card: CardFromState(state)}, err
	}); err != nil {
		return err
	}

	return RegisterCardTool(server, DeleteCard, group+"_delete", "Удалить "+label+" и связанные записи прогресса.", func(ctx context.Context, scope ports.CRUDScope, input Selector) (any, error) {
		id := int64(input.ID)
		if err := service.Delete(ctx, scope, id); err != nil {
			return nil, err
		}

		return cardDeleteResult{ID: strconv.FormatInt(id, 10), Deleted: true}, nil
	})
}

func registerBatchCardTools(server *Server, service cardService, kind question.Kind, group, label string) error {
	if err := RegisterCardTool(server, PutCard, group+"_put", "Создать или заменить "+label+" по UUID, либо заменить существующую карточку по ID. Передайте полный текст, тег и ответы.", func(ctx context.Context, scope ports.CRUDScope, input PutInput) (any, error) {
		state, err := service.Put(ctx, scope, catalog.CardPut{Target: input.Criteria(kind), State: input.State(kind)})

		return cardResult{Card: CardFromState(state)}, err
	}); err != nil {
		return err
	}

	if err := RegisterCardTool(server, UpdateCards, group+"_update_many", "Атомарно изменить указанные поля нескольких существующих карточек по ID.", func(ctx context.Context, scope ports.CRUDScope, input BatchInput[UpdateInput]) (any, error) {
		patches := make([]catalog.CardPatch, len(input.Items))
		for i, update := range input.Items {
			patch, fields := update.State(kind)
			patches[i] = catalog.CardPatch{State: patch, Fields: fields}
		}

		states, err := service.UpdateMany(ctx, scope, patches)

		return cardListResult{Items: cardsFromStates(states)}, err
	}); err != nil {
		return err
	}

	return RegisterCardTool(server, PutCards, group+"_put_many", "Атомарно создать или целиком заменить несколько карточек. Результаты возвращаются в порядке элементов запроса.", func(ctx context.Context, scope ports.CRUDScope, input BatchInput[PutInput]) (any, error) {
		items := make([]catalog.CardPut, len(input.Items))
		for i, put := range input.Items {
			items[i] = catalog.CardPut{Target: put.Criteria(kind), State: put.State(kind)}
		}

		states, err := service.PutMany(ctx, scope, items)

		return cardListResult{Items: cardsFromStates(states)}, err
	})
}

func cardsFromStates(states []question.State) []Card {
	cards := make([]Card, len(states))
	for i, state := range states {
		cards[i] = CardFromState(state)
	}

	return cards
}
