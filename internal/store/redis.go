package store

import (
	"context"

	"github.com/redis/go-redis/v9"
)

// RedisStore is a Store backed by a single Redis instance. This is
// intentionally the entire surface area a rate limiter can see — swap the
// constructor for one returning a Sentinel- or Cluster-aware
// redis.UniversalClient later, and nothing outside this file changes.
type RedisStore struct {
	client redis.UniversalClient
}

// NewRedisStore connects to Redis at addr (e.g. "localhost:6379").
func NewRedisStore(addr string) *RedisStore {
	return &RedisStore{
		client: redis.NewClient(&redis.Options{Addr: addr}),
	}
}

func (s *RedisStore) Eval(ctx context.Context, script Script, keys []string, args ...interface{}) (interface{}, error) {
	return redis.NewScript(script.Source).Run(ctx, s.client, keys, args...).Result()
}

func (s *RedisStore) Close() error {
	return s.client.Close()
}
