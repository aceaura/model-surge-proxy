package cache

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var ErrMiss = errors.New("cache miss")

type Backend interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Del(ctx context.Context, key string) error
	Ready(ctx context.Context) bool
}

type Cache struct {
	backend Backend
	ttl     time.Duration
}

func New(backend Backend, ttl time.Duration) *Cache {
	return &Cache{backend: backend, ttl: ttl}
}

func (c *Cache) enabled() bool { return c != nil && c.backend != nil }

func (c *Cache) Ready(ctx context.Context) bool {
	return c.enabled() && c.backend.Ready(ctx)
}

func (c *Cache) get(ctx context.Context, key string) ([]byte, error) {
	if !c.enabled() {
		return nil, ErrMiss
	}
	raw, err := c.backend.Get(ctx, key)
	if err != nil || len(raw) == 0 {
		return nil, ErrMiss
	}
	return raw, nil
}

func (c *Cache) set(ctx context.Context, key string, raw []byte) error {
	if !c.enabled() {
		return nil
	}
	return c.backend.Set(ctx, key, raw, c.ttl)
}

func (c *Cache) Invalidate(ctx context.Context, keys ...string) {
	if !c.enabled() {
		return
	}
	for _, key := range keys {
		_ = c.backend.Del(ctx, key)
	}
}

func ReadThrough[T any](ctx context.Context, c *Cache, key string, load func() (T, error)) (T, error) {
	var zero T
	if raw, err := c.get(ctx, key); err == nil {
		var value T
		if json.Unmarshal(raw, &value) == nil {
			return value, nil
		}
		c.Invalidate(ctx, key)
	}

	loaded, err := load()
	if err != nil {
		return zero, err
	}
	raw, err := json.Marshal(loaded)
	if err != nil {
		return loaded, nil
	}
	if err := c.set(ctx, key, raw); err != nil {
		c.Invalidate(ctx, key)
		return loaded, nil
	}
	if cached, err := c.get(ctx, key); err == nil {
		var value T
		if json.Unmarshal(cached, &value) == nil {
			return value, nil
		}
	}
	return loaded, nil
}

func WriteThrough[T any](ctx context.Context, c *Cache, key string, value T, persist func() error) error {
	if err := persist(); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		c.Invalidate(ctx, key)
		return nil
	}
	if err := c.set(ctx, key, raw); err != nil {
		c.Invalidate(ctx, key)
	}
	return nil
}
