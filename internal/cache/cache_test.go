package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newMemoryKV(t *testing.T) KV {
	t.Helper()
	kv, err := New("")
	if err != nil {
		t.Fatalf("new memory kv: %v", err)
	}
	t.Cleanup(func() { _ = kv.Close() })
	return kv
}

func TestMemorySetGetDel(t *testing.T) {
	kv := newMemoryKV(t)
	ctx := context.Background()

	if err := kv.Set(ctx, "k1", "v1", time.Minute); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, err := kv.Get(ctx, "k1")
	if err != nil || got != "v1" {
		t.Fatalf("get 不符: %q err=%v", got, err)
	}

	if err := kv.Del(ctx, "k1"); err != nil {
		t.Fatalf("del: %v", err)
	}
	if _, err := kv.Get(ctx, "k1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后应返回 ErrNotFound，实际 %v", err)
	}
}

func TestMemoryTTLExpiry(t *testing.T) {
	kv := newMemoryKV(t)
	ctx := context.Background()

	if err := kv.Set(ctx, "short", "v", 30*time.Millisecond); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, err := kv.Get(ctx, "short"); err != nil {
		t.Fatalf("过期前应可读: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if _, err := kv.Get(ctx, "short"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("过期后应返回 ErrNotFound，实际 %v", err)
	}
}

func TestMemoryIncr(t *testing.T) {
	kv := newMemoryKV(t)
	ctx := context.Background()

	for i := int64(1); i <= 3; i++ {
		n, err := kv.Incr(ctx, "counter", time.Minute)
		if err != nil {
			t.Fatalf("incr: %v", err)
		}
		if n != i {
			t.Fatalf("第 %d 次自增结果不符: %d", i, n)
		}
	}
}

func TestMemoryIncrKeepsTTL(t *testing.T) {
	kv := newMemoryKV(t)
	ctx := context.Background()

	if _, err := kv.Incr(ctx, "ttl-key", 40*time.Millisecond); err != nil {
		t.Fatalf("incr: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	// 过期后重新计数应从 1 开始（TTL 只在首次设置）
	n, err := kv.Incr(ctx, "ttl-key", time.Minute)
	if err != nil {
		t.Fatalf("incr after expiry: %v", err)
	}
	if n != 1 {
		t.Fatalf("过期后应重新从 1 开始，实际 %d", n)
	}
}

func TestMemoryGetMissing(t *testing.T) {
	kv := newMemoryKV(t)
	if _, err := kv.Get(context.Background(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("不存在的键应返回 ErrNotFound，实际 %v", err)
	}
}

func TestNewWithInvalidRedisURL(t *testing.T) {
	if _, err := New("not-a-url"); err == nil {
		t.Fatal("非法 Redis URL 应报错")
	}
}
