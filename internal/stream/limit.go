// Package stream 对可定位的媒体源做传输节流，HTTP Range 语义由 net/http 负责。
package stream

import (
	"context"
	"io"
	"math"
	"sync"
	"time"
)

type Policy struct {
	Burst          float64 // 起播可立即读取的字节数
	BytesPerSecond float64
}

// Pool 按播放实例和物理文件共享额度。零值可用，不启动后台清理协程。
type Pool struct {
	mu        sync.Mutex
	sessions  map[string]*bucket
	nextSweep time.Time
}

const (
	seekCooldown = 2 * time.Second
	idleTTL      = 2 * time.Minute
	maxSessions  = 4096
)

// Wrap 返回按额度读取的媒体源。没有可用速率时保留原始文件的零拷贝路径。
func (p *Pool) Wrap(ctx context.Context, key string, policy Policy, source io.ReadSeeker) io.ReadSeeker {
	if policy.Burst < 1 || policy.BytesPerSecond < 1 {
		return source
	}
	// 每次最多读约 100 ms 的数据，避免低码率文件等待整个复制缓冲区。
	chunk := min(32<<10, policy.Burst, max(1, math.Ceil(policy.BytesPerSecond/10)))
	return &reader{ctx: ctx, source: source, bucket: p.acquire(key, policy), chunk: int(chunk)}
}

func (p *Pool) acquire(key string, policy Policy) *bucket {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if p.sessions == nil {
		p.sessions = make(map[string]*bucket)
	}
	if !now.Before(p.nextSweep) {
		for k, b := range p.sessions {
			b.mu.Lock()
			idle := now.Sub(b.last) >= idleTTL
			b.mu.Unlock()
			if idle {
				delete(p.sessions, k)
			}
		}
		p.nextSweep = now.Add(time.Minute)
	}
	if b := p.sessions[key]; b != nil && b.policy == policy {
		return b
	}
	b := &bucket{policy: policy, last: now, tokens: policy.Burst, lastSeek: now}
	// 达到容量后新请求仍单独节流，避免无限保存客户端提供的会话标识。
	if len(p.sessions) < maxSessions {
		p.sessions[key] = b
	}
	return b
}

type bucket struct {
	policy    Policy
	mu        sync.Mutex
	last      time.Time
	tokens    float64
	next      int64
	lastSeek  time.Time
	lastStart int64
}

// 等待期间释放锁，允许其他 Range 请求继续使用共享额度。
func (b *bucket) wait(ctx context.Context, offset int64, first bool, want int) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mu.Lock()
		delay := b.allocate(time.Now(), offset, first, float64(want))
		b.mu.Unlock()
		if delay == 0 {
			return nil
		}
		first = false
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (b *bucket) allocate(now time.Time, offset int64, first bool, want float64) time.Duration {
	p := b.policy
	b.tokens = min(p.Burst, b.tokens+now.Sub(b.last).Seconds()*p.BytesPerSecond)
	b.last = now
	// 浏览器没有显式 seek 信号。仅在新请求明显跳离顺序读位置时补充额度，
	// 排除从头重试、相同起点和密集的头尾索引探测。
	if first {
		jump := math.Abs(float64(offset-b.next)) > p.Burst
		if jump && offset > 0 && offset != b.lastStart && now.Sub(b.lastSeek) >= seekCooldown {
			b.tokens = p.Burst
			b.lastSeek = now
		}
		b.lastStart = offset
	}
	if b.tokens < want {
		return time.Duration(math.Ceil((want - b.tokens) / p.BytesPerSecond * float64(time.Second)))
	}
	b.tokens -= want
	b.next = offset + int64(want)
	return 0
}

// 显式实现 Read/Seek，避免透传 os.File.WriteTo 绕开节流。
// ServeContent 会在读取前探测文件长度，只对实际读取计费。
type reader struct {
	ctx     context.Context
	source  io.ReadSeeker
	bucket  *bucket
	offset  int64
	started bool
	chunk   int
}

func (r *reader) Seek(off int64, whence int) (int64, error) {
	pos, err := r.source.Seek(off, whence)
	if err == nil {
		r.offset = pos
	}
	return pos, err
}

func (r *reader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.source.Read(buf[:min(r.chunk, len(buf))])
	if n == 0 {
		return 0, err
	}
	if waitErr := r.bucket.wait(r.ctx, r.offset, !r.started, n); waitErr != nil {
		return 0, waitErr
	}
	r.started = true
	r.offset += int64(n)
	return n, err
}
