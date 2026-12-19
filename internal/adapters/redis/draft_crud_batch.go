package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"bot/internal/ports"
	redisclient "github.com/redis/go-redis/v9"
)

var writeDrafts = redisclient.NewScript(`
for i, key in ipairs(KEYS) do
  local kind = redis.call('TYPE', key).ok
  if kind ~= 'none' and kind ~= 'string' then return {3, i} end
  if ARGV[1] == 'update' and kind == 'none' then return {1, i} end
  if ARGV[1] == 'create' and kind ~= 'none' then return {2, i} end
end
for i, key in ipairs(KEYS) do
  redis.call('SET', key, ARGV[i+2], 'EX', ARGV[2])
end
return {0, 0}
`)

func (d DraftRepository) UpdateMany(ctx context.Context, items []ports.CRUDItem[ports.Draft, ports.DraftCriteria, ports.DraftOpts]) ([]ports.Draft, error) {
	return d.write(ctx, items, "update")
}

func (d DraftRepository) PutMany(ctx context.Context, items []ports.CRUDItem[ports.Draft, ports.DraftCriteria, ports.DraftOpts]) ([]ports.Draft, error) {
	return d.write(ctx, items, "put")
}

func (d DraftRepository) write(ctx context.Context, items []ports.CRUDItem[ports.Draft, ports.DraftCriteria, ports.DraftOpts], mode string) ([]ports.Draft, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	result := make([]ports.Draft, 0, len(items))
	if len(items) == 0 {
		return result, nil
	}

	ttl := int64(d.ttl.Seconds())
	if ttl <= 0 {
		return nil, ports.ErrCRUDInvalid
	}

	keys := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	args := make([]any, 0, len(items)+2)
	args = append(args, mode, ttl)

	for i, item := range items {
		if item.Opts.Repository.LockForUpdate {
			return nil, fmt.Errorf("элемент %d: %w", i, ports.ErrCRUDUnsupportedOption)
		}

		key, err := draftTarget(item.Filter, mode != "create")
		if err != nil {
			return nil, fmt.Errorf("элемент %d: %w", i, err)
		}

		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("элемент %d: %w", i, ports.ErrCRUDConflict)
		}

		payload, err := json.Marshal(item.Entity)
		if err != nil {
			return nil, fmt.Errorf("элемент %d: %w", i, err)
		}

		seen[key] = struct{}{}
		keys = append(keys, key)
		args = append(args, payload)
		result = append(result, item.Entity)
	}

	values, err := writeDrafts.Run(ctx, d.client, keys, args...).Int64Slice()
	if err != nil {
		return nil, errors.Join(ports.ErrSaveUnknown, err, ctx.Err())
	}

	if len(values) != 2 {
		return nil, ports.ErrSaveUnknown
	}

	switch values[0] {
	case 0:
		return result, nil
	case 1:
		return nil, fmt.Errorf("элемент %d: %w", values[1]-1, ports.ErrCRUDNotFound)
	default:
		return nil, fmt.Errorf("элемент %d: %w", values[1]-1, ports.ErrCRUDConflict)
	}
}
