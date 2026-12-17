package redis

import (
	"bot/internal/config"
	"context"
	redisclient "github.com/redis/go-redis/v9"
)

func Connect(ctx context.Context, cfg *config.Redis) (*redisclient.Client, error) {
	client := redisclient.NewClient(&redisclient.Options{
		Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB, Username: cfg.User,
		MaxRetries: cfg.MaxRetries, DialTimeout: cfg.DialTimeout, ReadTimeout: cfg.ReadTimeout, WriteTimeout: cfg.WriteTimeout,
	})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}

	return client, nil
}
