package stream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestSharedRanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pool Pool
		data := bytes.Repeat([]byte("abcd"), 100000)
		policy := Policy{Burst: 10000, BytesPerSecond: 12000}
		request := func(method, span string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, "/stream", nil)
			req.Header.Set("Range", span)
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "audio/mp4")
			content := pool.Wrap(req.Context(), "player", policy, bytes.NewReader(data))
			http.ServeContent(rec, req, "song", time.Time{}, content)
			return rec
		}
		start := time.Now()
		if r := request("HEAD", "bytes=0-9999"); r.Code != 206 || r.Body.Len() != 0 {
			t.Fatal(r.Code)
		}
		if r := request("GET", "bytes=500000-"); r.Code != 416 {
			t.Fatal(r.Code)
		}
		if r := request("GET", "bytes=0-9999"); r.Code != 206 || r.Body.Len() != 10000 || time.Since(start) != 0 {
			t.Fatal("initial burst", r.Code, time.Since(start))
		}
		r := request("GET", "bytes=10000-21999")
		if r.Code != 206 || r.Header().Get("Content-Range") != "bytes 10000-21999/400000" || !bytes.Equal(r.Body.Bytes(), data[10000:22000]) || time.Since(start) != time.Second {
			t.Fatal("sequential range", r.Code, time.Since(start))
		}
		request("GET", "bytes=0-11999")
		if time.Since(start) != 2*time.Second {
			t.Fatal("retry got a second burst", time.Since(start))
		}
		request("GET", "bytes=200000-209999")
		if time.Since(start) != 2*time.Second {
			t.Fatal("seek did not refill")
		}
		request("GET", "bytes=200000-211999")
		if time.Since(start) != 3*time.Second {
			t.Fatal("duplicate seek refilled")
		}
	})
}

func TestConcurrentAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pool Pool
		policy := Policy{Burst: 1000, BytesPerSecond: 1000}
		read := func(ctx context.Context, key string) error {
			_, err := io.Copy(io.Discard, pool.Wrap(ctx, key, policy, bytes.NewReader(make([]byte, 1000))))
			return err
		}
		start := time.Now()
		done := make(chan error, 3)
		for _, k := range []string{"a", "a", "b"} {
			go func() { done <- read(t.Context(), k) }()
		}
		for range 3 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if time.Since(start) != time.Second {
			t.Fatal(time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() { done <- read(ctx, "a") }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || time.Since(start) != time.Second {
			t.Fatal(err, time.Since(start))
		}
	})
}

func TestPoolLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pool Pool
		policy := Policy{Burst: 100, BytesPerSecond: 120}
		raw := bytes.NewReader(nil)
		if pool.Wrap(t.Context(), "disabled", Policy{}, raw) != raw {
			t.Fatal("disabled stream wrapped")
		}
		old := pool.acquire("a", policy)
		if old != pool.acquire("a", policy) {
			t.Fatal("same session replaced")
		}
		policy.BytesPerSecond = 150
		if old == pool.acquire("a", policy) {
			t.Fatal("changed policy ignored")
		}
		time.Sleep(idleTTL)
		pool.acquire("b", policy)
		if len(pool.sessions) != 1 || pool.sessions["a"] != nil {
			t.Fatal("idle session retained")
		}
	})
}
