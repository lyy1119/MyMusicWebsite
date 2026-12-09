// Package cache 提供验证码、会话、限流所需的临时存储。
// 生产环境用 Redis（REDIS_URL 注入）；本地未配置 Redis 时退回进程内实现，
// 保证 `go run .` 开箱可用，同时行为接口一致（TTL、自增、过期）。
package cache

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrNotFound 表示键不存在或已过期。
var ErrNotFound = errors.New("cache: key not found")

type KV interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Del(ctx context.Context, keys ...string) error
	// Incr 自增并设置 TTL（仅首次设置时生效），返回自增后的值。
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
	Close() error
}

// New 根据 redisURL 选择实现；空串走内存实现。
func New(redisURL string) (KV, error) {
	if redisURL == "" {
		return newMemory(), nil
	}
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	return &redisKV{client: redis.NewClient(opt)}, nil
}

type redisKV struct{ client *redis.Client }

func (r *redisKV) Get(ctx context.Context, key string) (string, error) {
	v, err := r.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrNotFound
	}
	return v, err
}

func (r *redisKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return r.client.Set(ctx, key, value, ttl).Err()
}

func (r *redisKV) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return r.client.Del(ctx, keys...).Err()
}

func (r *redisKV) Incr(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	n, err := r.client.Incr(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if n == 1 && ttl > 0 {
		_ = r.client.Expire(ctx, key, ttl).Err()
	}
	return n, nil
}

func (r *redisKV) Close() error { return r.client.Close() }

// memory 是单进程实现，仅用于本地开发与测试；重启即清空。
type memory struct {
	mu   sync.Mutex
	data map[string]memEntry
}

type memEntry struct {
	value     string
	expiresAt time.Time
}

func newMemory() *memory { return &memory{data: make(map[string]memEntry)} }

func (m *memory) now() time.Time { return time.Now() }

func (m *memory) Get(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok || (!e.expiresAt.IsZero() && m.now().After(e.expiresAt)) {
		delete(m.data, key)
		return "", ErrNotFound
	}
	return e.value, nil
}

func (m *memory) Set(_ context.Context, key, value string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := memEntry{value: value}
	if ttl > 0 {
		e.expiresAt = m.now().Add(ttl)
	}
	m.data[key] = e
	return nil
}

func (m *memory) Del(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.data, k)
	}
	return nil
}

func (m *memory) Incr(_ context.Context, key string, ttl time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok || (!e.expiresAt.IsZero() && m.now().After(e.expiresAt)) {
		exp := time.Time{}
		if ttl > 0 {
			exp = m.now().Add(ttl)
		}
		m.data[key] = memEntry{value: "1", expiresAt: exp}
		return 1, nil
	}
	n, _ := strconv.ParseInt(e.value, 10, 64)
	n++
	e.value = strconv.FormatInt(n, 10)
	m.data[key] = e
	return n, nil
}

func (m *memory) Close() error { return nil }
