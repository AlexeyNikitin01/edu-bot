package catalog

import (
	"context"
	"slices"
	"strings"

	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

type MCPCardService struct {
	store ports.QuestionCRUD
	kind  question.Kind
}

func NewMCPCardService(store ports.QuestionCRUD, kind question.Kind) MCPCardService {
	return MCPCardService{store: store, kind: kind}
}

type CardPatch struct {
	State  question.State
	Fields ports.QuestionFields
}

type CardPut struct {
	Target ports.QuestionCriteria
	State  question.State
}

type cardItem = ports.CRUDItem[question.State, ports.QuestionCriteria, ports.QuestionOpts]

func mcpCardOptions(entity ports.QuestionOpts) ports.Opts[ports.QuestionOpts] {
	return ports.Opts[ports.QuestionOpts]{Entity: entity, Decorator: ports.DecoratorOpts{Source: ports.CRUDSourceMCP}}
}

func (s MCPCardService) filter(scope ports.CRUDScope, criteria ports.QuestionCriteria) (ports.Filter[ports.QuestionCriteria], error) {
	if scope.LearnerID <= 0 {
		return ports.Filter[ports.QuestionCriteria]{}, ErrMCPUnauthorized
	}

	if s.kind != question.Card && s.kind != question.Task {
		return ports.Filter[ports.QuestionCriteria]{}, ports.ErrCRUDInvalid
	}

	criteria.Kind = s.kind

	return ports.Filter[ports.QuestionCriteria]{Scope: scope, Criteria: criteria}, nil
}

func (s MCPCardService) Create(ctx context.Context, scope ports.CRUDScope, state question.State) (question.State, error) {
	return s.create(ctx, scope, state, ports.QuestionOpts{})
}

func (s MCPCardService) CreateWithTag(ctx context.Context, scope ports.CRUDScope, name string, state question.State) (tag.TopicState, question.State, error) {
	topic, err := tag.NewTopic(name)
	if err != nil {
		return tag.TopicState{}, question.State{}, ports.ErrCRUDInvalid
	}

	created := topic.State()

	card, err := s.create(ctx, scope, state, ports.QuestionOpts{NewTagName: created.Name})
	if err != nil {
		return tag.TopicState{}, question.State{}, err
	}

	created.ID = card.TagID

	return created, card, nil
}

func (s MCPCardService) create(ctx context.Context, scope ports.CRUDScope, state question.State, opts ports.QuestionOpts) (question.State, error) {
	filter, err := s.filter(scope, ports.QuestionCriteria{})
	if err != nil {
		return question.State{}, err
	}

	if state.ID != 0 || state.Deleted || state.TagID < 0 || (state.TagID > 0) == (opts.NewTagName != "") ||
		strings.TrimSpace(state.Text) == "" || len(state.Answers) == 0 {
		return question.State{}, ports.ErrCRUDInvalid
	}

	for _, answer := range state.Answers {
		if answer.ID != 0 || answer.QuestionID != 0 || answer.Deleted {
			return question.State{}, ports.ErrCRUDInvalid
		}
	}

	state.Kind = s.kind
	saved, err := s.store.Create(ctx, filter, state, mcpCardOptions(opts))

	return activeCard(saved), err
}

func (s MCPCardService) Get(ctx context.Context, scope ports.CRUDScope, criteria ports.QuestionCriteria) (question.State, error) {
	filter, err := s.filter(scope, ports.QuestionCriteria{ID: criteria.ID, ClientKey: criteria.ClientKey})
	if err != nil {
		return question.State{}, err
	}

	if !validCardTarget(criteria) {
		return question.State{}, ports.ErrCRUDInvalid
	}

	state, err := s.store.Get(ctx, filter, mcpCardOptions(ports.QuestionOpts{}))

	return activeCard(state), err
}

func (s MCPCardService) List(ctx context.Context, scope ports.CRUDScope, criteria ports.QuestionCriteria, limit int) ([]question.State, int64, error) {
	filter, err := s.filter(scope, ports.QuestionCriteria{TagID: criteria.TagID, AfterID: criteria.AfterID})
	if err != nil {
		return nil, 0, err
	}

	if criteria.TagID < 0 || criteria.AfterID < 0 || limit < 1 || limit > 100 {
		return nil, 0, ports.ErrCRUDInvalid
	}

	states, err := s.store.All(ctx, filter, mcpCardOptions(ports.QuestionOpts{Limit: limit + 1}))
	if err != nil {
		return nil, 0, err
	}

	var cursor int64

	if len(states) > limit {
		states = states[:limit]
		cursor = states[limit-1].ID
	}

	return activeCards(states), cursor, nil
}

func (s MCPCardService) Update(ctx context.Context, scope ports.CRUDScope, patch question.State, fields ports.QuestionFields) (question.State, error) {
	item, err := s.prepareUpdate(scope, CardPatch{State: patch, Fields: fields})
	if err != nil {
		return question.State{}, err
	}

	saved, err := s.store.Update(ctx, item.Filter, item.Entity, item.Opts)

	return activeCard(saved), err
}

func (s MCPCardService) prepareUpdate(scope ports.CRUDScope, input CardPatch) (cardItem, error) {
	patch, fields := input.State, input.Fields

	filter, err := s.filter(scope, ports.QuestionCriteria{ID: patch.ID})
	if err != nil {
		return cardItem{}, err
	}

	const editable = ports.QuestionText | ports.QuestionTag | ports.QuestionAnswers
	if patch.ID <= 0 || patch.Deleted || fields == 0 || fields & ^editable != 0 {
		return cardItem{}, ports.ErrCRUDInvalid
	}

	patch.Kind = s.kind
	opts := mcpCardOptions(ports.QuestionOpts{PatchFields: fields})
	opts.Repository.LockForUpdate = true

	return cardItem{Filter: filter, Entity: patch, Opts: opts}, nil
}

func (s MCPCardService) Put(ctx context.Context, scope ports.CRUDScope, input CardPut) (question.State, error) {
	item, err := s.preparePut(scope, input)
	if err != nil {
		return question.State{}, err
	}

	saved, err := s.store.Put(ctx, item.Filter, item.Entity, item.Opts)

	return activeCard(saved), err
}

func (s MCPCardService) preparePut(scope ports.CRUDScope, input CardPut) (cardItem, error) {
	filter, err := s.filter(scope, ports.QuestionCriteria{ID: input.Target.ID, ClientKey: input.Target.ClientKey})
	if err != nil {
		return cardItem{}, err
	}

	state := input.State
	if !validCardTarget(filter.Criteria) || state.ID != 0 || state.Deleted || state.TagID <= 0 ||
		strings.TrimSpace(state.Text) == "" || len(state.Answers) == 0 {
		return cardItem{}, ports.ErrCRUDInvalid
	}

	state.Kind = s.kind

	return cardItem{Filter: filter, Entity: state, Opts: mcpCardOptions(ports.QuestionOpts{})}, nil
}

func (s MCPCardService) UpdateMany(ctx context.Context, scope ports.CRUDScope, inputs []CardPatch) ([]question.State, error) {
	return runCardBatch(ctx, scope, inputs, s.prepareUpdate, s.store.UpdateMany)
}

func (s MCPCardService) PutMany(ctx context.Context, scope ports.CRUDScope, inputs []CardPut) ([]question.State, error) {
	return runCardBatch(ctx, scope, inputs, s.preparePut, s.store.PutMany)
}

func runCardBatch[T any](ctx context.Context, scope ports.CRUDScope, inputs []T, prepare func(ports.CRUDScope, T) (cardItem, error), run func(context.Context, []cardItem) ([]question.State, error)) ([]question.State, error) {
	if scope.LearnerID <= 0 {
		return nil, ErrMCPUnauthorized
	}

	if len(inputs) > 100 {
		return nil, ports.ErrCRUDInvalid
	}

	items := make([]cardItem, len(inputs))
	for i, input := range inputs {
		item, err := prepare(scope, input)
		if err != nil {
			return nil, &ports.CRUDItemError{Index: i, Err: err}
		}

		items[i] = item
	}

	states, err := run(ctx, items)
	if err != nil {
		return nil, err
	}

	return activeCards(states), nil
}

func (s MCPCardService) Delete(ctx context.Context, scope ports.CRUDScope, id int64) error {
	filter, err := s.filter(scope, ports.QuestionCriteria{ID: id})
	if err != nil {
		return err
	}

	if id <= 0 {
		return ports.ErrCRUDInvalid
	}

	return s.store.Delete(ctx, filter, question.State{}, mcpCardOptions(ports.QuestionOpts{}))
}

func activeCard(state question.State) question.State {
	state.Answers = slices.DeleteFunc(slices.Clone(state.Answers), func(a question.Answer) bool { return a.Deleted })

	return state
}

func activeCards(states []question.State) []question.State {
	for i := range states {
		states[i] = activeCard(states[i])
	}

	return states
}

func validCardTarget(criteria ports.QuestionCriteria) bool {
	return criteria.ID > 0 && criteria.ClientKey == "" || criteria.ID == 0 && criteria.ClientKey != ""
}
