package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestStatusRecorderPassesThrough 验证日志包装器没有削弱底层 ResponseWriter 的能力：
// sendfile（io.ReaderFrom）、Flush、ResponseController 都必须能透传到原始 writer。
func TestStatusRecorderPassesThrough(t *testing.T) {
	inner := &capWriter{header: http.Header{}}
	rec := &statusRecorder{ResponseWriter: inner, status: http.StatusOK}

	// ReadFrom：应直接调用内层的 ReadFrom（模拟 sendfile 路径）
	src := strings.NewReader("hello world")
	n, err := rec.ReadFrom(src)
	if err != nil || n != int64(len("hello world")) {
		t.Fatalf("ReadFrom 结果不符: n=%d err=%v", n, err)
	}
	if !inner.usedReadFrom {
		t.Fatal("ReadFrom 应透传到内层 writer")
	}
	if rec.status != http.StatusOK {
		t.Fatalf("状态码应为 200，实际 %d", rec.status)
	}

	// Flush
	rec.Flush()
	if !inner.flushed {
		t.Fatal("Flush 应透传到内层 writer")
	}

	// Unwrap：ResponseController 依赖它
	if got := rec.Unwrap(); got != http.ResponseWriter(inner) {
		t.Fatal("Unwrap 应返回原始 ResponseWriter")
	}
}

// TestStatusRecorderWriteHeaderOnce 验证重复 WriteHeader 不会重复写出。
func TestStatusRecorderWriteHeaderOnce(t *testing.T) {
	inner := &capWriter{header: http.Header{}}
	rec := &statusRecorder{ResponseWriter: inner, status: http.StatusOK}

	rec.WriteHeader(http.StatusCreated)
	rec.WriteHeader(http.StatusInternalServerError)
	if inner.writeHeaderCalls != 1 {
		t.Fatalf("WriteHeader 应只调用一次，实际 %d", inner.writeHeaderCalls)
	}
	if rec.status != http.StatusCreated {
		t.Fatalf("状态码应为第一次的 201，实际 %d", rec.status)
	}

	// Write 之前未显式写头时应自动补 200
	inner2 := &capWriter{header: http.Header{}}
	rec2 := &statusRecorder{ResponseWriter: inner2, status: http.StatusOK}
	if _, err := rec2.Write([]byte("x")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if rec2.status != http.StatusOK {
		t.Fatalf("隐式状态码应为 200，实际 %d", rec2.status)
	}
}

// TestMediaResponseUsesRange 验证流媒体支持 Range，且经过包装器后行为不变。
func TestMediaResponseUsesRange(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		http.ServeContent(rec, r, "x.bin", time.Time{}, bytes.NewReader(body))
	}))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Range", "bytes=0-1023")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("应返回 206，实际 %d", resp.StatusCode)
	}
	got, _ := io.ReadAll(resp.Body)
	if len(got) != 1024 {
		t.Fatalf("应只返回 1024 字节，实际 %d", len(got))
	}
}

// capWriter 记录内层 writer 被调用的能力方法。
type capWriter struct {
	header           http.Header
	writeHeaderCalls int
	usedReadFrom     bool
	flushed          bool
}

func (w *capWriter) Header() http.Header { return w.header }

func (w *capWriter) Write(p []byte) (int, error) { return len(p), nil }

func (w *capWriter) WriteHeader(int) { w.writeHeaderCalls++ }

func (w *capWriter) ReadFrom(src io.Reader) (int64, error) {
	w.usedReadFrom = true
	return io.Copy(io.Discard, src)
}

func (w *capWriter) Flush() { w.flushed = true }
