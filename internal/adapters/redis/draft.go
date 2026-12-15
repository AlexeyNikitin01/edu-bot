package redis

import (
	"context"
	"errors"
	"strconv"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"
	redisclient "github.com/redis/go-redis/v9"
)

type Drafts struct {
	repository draftCRUD
	observe    func(context.Context, func(context.Context) error) error
}

type draftCRUD interface {
	Get(context.Context, ports.Filter[ports.DraftCriteria], ports.Opts[ports.DraftOpts]) (ports.Draft, error)
	Put(context.Context, ports.Filter[ports.DraftCriteria], ports.Draft, ports.Opts[ports.DraftOpts]) (ports.Draft, error)
	Delete(context.Context, ports.Filter[ports.DraftCriteria], ports.Draft, ports.Opts[ports.DraftOpts]) error
}

func NewDrafts(client *redisclient.Client, ttl time.Duration, observe func(context.Context, func(context.Context) error) error) Drafts {
	return Drafts{repository: NewDraftRepository(client, ttl), observe: observe}
}

func NewCRUDDrafts(repository draftCRUD) Drafts {
	return Drafts{repository: repository}
}

func draftKey(id learner.ID) string {
	return "user:" + strconv.FormatInt(int64(id), 10) + ":draft"
}

func draftFilter(id learner.ID) ports.Filter[ports.DraftCriteria] {
	return ports.Filter[ports.DraftCriteria]{Scope: ports.CRUDScope{LearnerID: id}, Criteria: ports.DraftCriteria{LearnerID: id}}
}

func draftOpts() ports.Opts[ports.DraftOpts] {
	return ports.Opts[ports.DraftOpts]{Decorator: ports.DecoratorOpts{Source: ports.CRUDSourceDraft}}
}

func (d Drafts) Get(ctx context.Context, id learner.ID) (draft ports.Draft, found bool, err error) {
	err = d.run(ctx, func(ctx context.Context) error {
		var err error

		draft, err = d.repository.Get(ctx, draftFilter(id), draftOpts())
		if errors.Is(err, ports.ErrCRUDNotFound) {
			return nil
		}

		found = err == nil

		return err
	})

	return draft, found, err
}

func (d Drafts) Put(ctx context.Context, id learner.ID, draft ports.Draft) error {
	return d.run(ctx, func(ctx context.Context) error {
		_, err := d.repository.Put(ctx, draftFilter(id), draft, draftOpts())

		return err
	})
}

func (d Drafts) Delete(ctx context.Context, id learner.ID) error {
	return d.run(ctx, func(ctx context.Context) error {
		err := d.repository.Delete(ctx, draftFilter(id), ports.Draft{}, draftOpts())
		if errors.Is(err, ports.ErrCRUDNotFound) {
			return nil
		}

		return err
	})
}

func (d Drafts) run(ctx context.Context, call func(context.Context) error) error {
	if d.observe == nil {
		return call(ctx)
	}

	return d.observe(ctx, call)
}
