package api

import (
	"sync"
	"time"
)

// ipRateLimiter 是极简的内存限流器：同一个 key 在 window 秒内最多 limit 次。
//
// 只用于注册这类低频公开接口；单实例内存即可（多实例部署另说）。
type ipRateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	lastGC time.Time
}

func newIPRateLimiter() *ipRateLimiter {
	return &ipRateLimiter{hits: make(map[string][]time.Time), lastGC: time.Now()}
}

func (l *ipRateLimiter) allow(key string, limit int, windowSeconds int) bool {
	now := time.Now()
	window := time.Duration(windowSeconds) * time.Second

	l.mu.Lock()
	defer l.mu.Unlock()

	// 顺带清理过期数据，避免长期运行内存膨胀
	if now.Sub(l.lastGC) > time.Minute {
		for k, times := range l.hits {
			kept := times[:0]
			for _, t := range times {
				if now.Sub(t) < window {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(l.hits, k)
			} else {
				l.hits[k] = kept
			}
		}
		l.lastGC = now
	}

	times := l.hits[key]
	kept := times[:0]
	for _, t := range times {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}
