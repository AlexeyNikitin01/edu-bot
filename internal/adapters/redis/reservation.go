package redis

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/ports"

	redisclient "github.com/redis/go-redis/v9"
)

type Reservations struct {
	client  *redisclient.Client
	ttl     time.Duration
	observe func(context.Context, func(context.Context) error) error
}

func NewReservations(client *redisclient.Client, ttl time.Duration, observe func(context.Context, func(context.Context) error) error) Reservations {
	return Reservations{client: client, ttl: ttl, observe: observe}
}

func waitingKey(id learner.ID) string { return "user:" + strconv.FormatInt(int64(id), 10) + ":waiting" }

func ownerKey(id learner.ID) string { return waitingKey(id) + ":owner" }

const legacyWaitingSet = "bot:waiting_users"

func claimValue(c ports.Claim) string {
	if c.QuestionID == 0 {
		return c.Owner
	}

	return strconv.FormatInt(c.QuestionID, 10) + ":" + c.Owner
}

func (r Reservations) Acquire(ctx context.Context, id learner.ID, claim ports.Claim) (bool, error) {
	return r.Replace(ctx, id, ports.Claim{}, claim)
}

func (r Reservations) Replace(ctx context.Context, id learner.ID, current, next ports.Claim) (won bool, err error) {
	err = r.run(ctx, func(ctx context.Context) error {
		result, err := replaceWaiting.Run(ctx, r.client, []string{waitingKey(id), ownerKey(id), legacyWaitingSet},
			claimValue(current), claimValue(next), max(int64(1), r.ttl.Milliseconds()), int64(id)).Int()
		won = result == 1

		return err
	})

	return won, err
}

func (r Reservations) Current(ctx context.Context, id learner.ID) (claim ports.Claim, err error) {
	err = r.run(ctx, func(ctx context.Context) error {
		values, err := r.client.MGet(ctx, waitingKey(id), ownerKey(id)).Result()
		if err != nil {
			return err
		}

		if values[0] == nil {
			return nil
		}

		value, ok := values[1].(string)
		if !ok {
			value, ok = values[0].(string)
			if !ok {
				return errors.New("повреждён флаг ожидания")
			}
		}

		prefix, owner, found := strings.Cut(value, ":")
		if !found {
			claim = ports.Claim{Owner: value}
			return nil
		}

		id, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil || id <= 0 || owner == "" {
			return errors.New("повреждён резерв выдачи")
		}

		claim = ports.Claim{Owner: owner, QuestionID: id}

		return nil
	})

	return claim, err
}

var replaceWaiting = redisclient.NewScript(`
local waiting = redis.call("GET", KEYS[1])
local current = waiting and (redis.call("GET", KEYS[2]) or waiting) or ""
if current ~= ARGV[1] then
	return 0
end
redis.call("SREM", KEYS[3], ARGV[4])
redis.call("SET", KEYS[1], "1", "PX", ARGV[3])
redis.call("SET", KEYS[2], ARGV[2], "PX", ARGV[3])
return 1
`)

var releaseWaiting = redisclient.NewScript(`
local waiting = redis.call("GET", KEYS[1])
local owner = redis.call("GET", KEYS[2])
if not waiting or (owner and owner ~= ARGV[1]) or (not owner and waiting ~= ARGV[1]) then
	return 0
end
redis.call("DEL", KEYS[1], KEYS[2])
redis.call("SREM", KEYS[3], ARGV[2])
return 1
`)

func (r Reservations) Release(ctx context.Context, id learner.ID, claim ports.Claim) error {
	return r.run(ctx, func(ctx context.Context) error {
		return releaseWaiting.Run(ctx, r.client, []string{waitingKey(id), ownerKey(id), legacyWaitingSet}, claimValue(claim), int64(id)).Err()
	})
}

func (r Reservations) run(ctx context.Context, call func(context.Context) error) error {
	if r.observe == nil {
		return call(ctx)
	}

	return r.observe(ctx, call)
}
