package redis

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	redisclient "github.com/redis/go-redis/v9"
)

type Drafts struct {
	client  *redisclient.Client
	ttl     time.Duration
	observe func(context.Context, func(context.Context) error) error
}

func NewDrafts(client *redisclient.Client, ttl time.Duration, observe func(context.Context, func(context.Context) error) error) Drafts {
	return Drafts{client: client, ttl: ttl, observe: observe}
}

func draftKey(id learner.ID) string {
	return "user:" + strconv.FormatInt(int64(id), 10) + ":draft"
}

func (d Drafts) Get(ctx context.Context, id learner.ID) (draft catalog.Draft, found bool, err error) {
	err = d.run(ctx, func(ctx context.Context) error {
		data, err := d.client.Get(ctx, draftKey(id)).Bytes()
		if errors.Is(err, redisclient.Nil) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return json.Unmarshal(data, &draft)
	})
	return draft, found, err
}

func (d Drafts) Put(ctx context.Context, id learner.ID, draft catalog.Draft) error {
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	return d.run(ctx, func(ctx context.Context) error { return d.client.SetEx(ctx, draftKey(id), data, d.ttl).Err() })
}

func (d Drafts) Delete(ctx context.Context, id learner.ID) error {
	return d.run(ctx, func(ctx context.Context) error { return d.client.Del(ctx, draftKey(id)).Err() })
}

func (d Drafts) run(ctx context.Context, call func(context.Context) error) error {
	if d.observe == nil {
		return call(ctx)
	}
	return d.observe(ctx, call)
}
