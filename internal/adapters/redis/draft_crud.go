package redis

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"bot/internal/ports"
	redisclient "github.com/redis/go-redis/v9"
)

type DraftRepository struct {
	client *redisclient.Client
	ttl    time.Duration
}

func NewDraftRepository(client *redisclient.Client, ttl time.Duration) DraftRepository {
	return DraftRepository{client: client, ttl: ttl}
}

var _ ports.DraftCRUD = DraftRepository{}

func draftTarget(filter ports.Filter[ports.DraftCriteria], exact bool) (string, error) {
	id := filter.Scope.LearnerID
	if id <= 0 || filter.Criteria.LearnerID < 0 || exact && filter.Criteria.LearnerID == 0 {
		return "", ports.ErrCRUDInvalid
	}

	if filter.Criteria.LearnerID != 0 && filter.Criteria.LearnerID != id {
		return "", ports.ErrCRUDNotFound
	}

	return draftKey(id), nil
}

func (d DraftRepository) read(ctx context.Context, filter ports.Filter[ports.DraftCriteria], opts ports.Opts[ports.DraftOpts], exact bool) (ports.Draft, error) {
	var draft ports.Draft
	if err := ctx.Err(); err != nil {
		return draft, err
	}

	if opts.Repository.LockForUpdate {
		return draft, ports.ErrCRUDUnsupportedOption
	}

	key, err := draftTarget(filter, exact)
	if err != nil {
		return draft, err
	}

	data, err := d.client.Get(ctx, key).Bytes()
	if errors.Is(err, redisclient.Nil) {
		return draft, ports.ErrCRUDNotFound
	}

	if err != nil {
		return draft, err
	}

	err = json.Unmarshal(data, &draft)

	return draft, err
}

func (d DraftRepository) Get(ctx context.Context, filter ports.Filter[ports.DraftCriteria], opts ports.Opts[ports.DraftOpts]) (ports.Draft, error) {
	return d.read(ctx, filter, opts, true)
}

func (d DraftRepository) All(ctx context.Context, filter ports.Filter[ports.DraftCriteria], opts ports.Opts[ports.DraftOpts]) ([]ports.Draft, error) {
	draft, err := d.read(ctx, filter, opts, false)
	if errors.Is(err, ports.ErrCRUDNotFound) {
		return []ports.Draft{}, nil
	}

	if err != nil {
		return nil, err
	}

	return []ports.Draft{draft}, nil
}

func (d DraftRepository) Create(ctx context.Context, filter ports.Filter[ports.DraftCriteria], draft ports.Draft, opts ports.Opts[ports.DraftOpts]) (ports.Draft, error) {
	return d.writeOne(ctx, filter, draft, opts, "create")
}

func (d DraftRepository) Update(ctx context.Context, filter ports.Filter[ports.DraftCriteria], draft ports.Draft, opts ports.Opts[ports.DraftOpts]) (ports.Draft, error) {
	return d.writeOne(ctx, filter, draft, opts, "update")
}

func (d DraftRepository) Put(ctx context.Context, filter ports.Filter[ports.DraftCriteria], draft ports.Draft, opts ports.Opts[ports.DraftOpts]) (ports.Draft, error) {
	return d.writeOne(ctx, filter, draft, opts, "put")
}

func (d DraftRepository) Delete(ctx context.Context, filter ports.Filter[ports.DraftCriteria], _ ports.Draft, opts ports.Opts[ports.DraftOpts]) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if opts.Repository.LockForUpdate {
		return ports.ErrCRUDUnsupportedOption
	}

	key, err := draftTarget(filter, true)
	if err != nil {
		return err
	}

	count, err := d.client.Del(ctx, key).Result()
	if err != nil {
		return err
	}

	if count == 0 {
		return ports.ErrCRUDNotFound
	}

	return nil
}

func (d DraftRepository) writeOne(ctx context.Context, filter ports.Filter[ports.DraftCriteria], draft ports.Draft, opts ports.Opts[ports.DraftOpts], mode string) (ports.Draft, error) {
	result, err := d.write(ctx, []ports.CRUDItem[ports.Draft, ports.DraftCriteria, ports.DraftOpts]{{Filter: filter, Entity: draft, Opts: opts}}, mode)
	if err != nil {
		return ports.Draft{}, err
	}

	return result[0], nil
}
