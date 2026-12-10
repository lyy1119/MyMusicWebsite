package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// tusRequest 发一个带 tus 头的请求。
func (e *testEnv) tusRequest(method, path string, body []byte, token string, headers map[string]string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// TestTusUploadResumeViaHead 覆盖「中断后 HEAD 查偏移 → 继续 PATCH → 收尾」这条链路。
// 重点验证 HEAD 不依赖 tusd 的上传锁，能立即返回磁盘上的真实偏移。
func TestTusUploadResumeViaHead(t *testing.T) {
	env := newTestEnv(t)
	user := env.mkUser("u-tus", "tususer", "tus@example.com", "user", "pass12345")
	tok := env.login("tususer", "pass12345")

	total := 2 << 20 // 2 MiB
	rec := env.tusRequest(http.MethodPost, "/api/media/uploads", nil, tok, map[string]string{
		"Upload-Length":   strconv.Itoa(total),
		"Upload-Metadata": "filename " + b64("resume.mp3") + ",kind_hint " + b64("audio"),
		"Content-Length":  "0",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建上传会话应 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if location == "" {
		t.Fatalf("响应缺少 Location: %v", rec.Header())
	}
	path := strings.TrimPrefix(location, "http://example.com")
	if !strings.HasPrefix(path, "/api/media/uploads/") {
		t.Fatalf("Location 不合法: %s", location)
	}

	// 先传一半
	half := bytes.Repeat([]byte("a"), total/2)
	rec = env.tusRequest(http.MethodPatch, path, half, tok, map[string]string{
		"Upload-Offset": "0",
		"Content-Type":  "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PATCH 前半段应 204，实际 %d %s", rec.Code, rec.Body.String())
	}

	// HEAD 应立刻返回真实偏移（不受上传锁影响）
	rec = env.tusRequest(http.MethodHead, path, nil, tok, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("HEAD 应 204，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Upload-Offset"); got != strconv.Itoa(total/2) {
		t.Fatalf("Upload-Offset 应为 %d，实际 %s", total/2, got)
	}
	if got := rec.Header().Get("Upload-Length"); got != strconv.Itoa(total) {
		t.Fatalf("Upload-Length 应为 %d，实际 %s", total, got)
	}

	// 续传剩余部分
	rest := bytes.Repeat([]byte("b"), total/2)
	rec = env.tusRequest(http.MethodPatch, path, rest, tok, map[string]string{
		"Upload-Offset": strconv.Itoa(total / 2),
		"Content-Type":  "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PATCH 续传应 204，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 收尾结果应可查询到文件
	uploadID := path[strings.LastIndex(path, "/")+1:]
	rec = env.do(http.MethodGet, "/api/media/uploads/"+uploadID+"/result", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("查询结果应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	file, ok := body["file"].(map[string]any)
	if !ok {
		t.Fatalf("结果应包含 file: %v", body)
	}
	if size, _ := file["size_bytes"].(float64); int64(size) != int64(total) {
		t.Fatalf("落库文件大小应为 %d，实际 %v", total, file["size_bytes"])
	}
	_ = user
}

// TestTusHeadRequiresOwnership 验证别人的上传会话不能查进度。
func TestTusHeadRequiresOwnership(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-tus-a", "tusa", "tusa@example.com", "user", "pass12345")
	env.mkUser("u-tus-b", "tusb", "tusb@example.com", "user", "pass12345")
	tokA := env.login("tusa", "pass12345")
	tokB := env.login("tusb", "pass12345")

	rec := env.tusRequest(http.MethodPost, "/api/media/uploads", nil, tokA, map[string]string{
		"Upload-Length":   "1024",
		"Upload-Metadata": "filename " + b64("x.mp3"),
	})
	path := strings.TrimPrefix(rec.Header().Get("Location"), "http://example.com")

	if rec := env.tusRequest(http.MethodHead, path, nil, tokB, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("他人查询应 403，实际 %d", rec.Code)
	}
	if rec := env.tusRequest(http.MethodHead, path, nil, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录查询应 401，实际 %d", rec.Code)
	}
}

// b64 是 tus 的 Upload-Metadata 值编码（base64 标准编码）。
func b64(v string) string {
	const table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	src := []byte(v)
	var out strings.Builder
	for i := 0; i < len(src); i += 3 {
		var b [3]byte
		n := copy(b[:], src[i:])
		out.WriteByte(table[b[0]>>2])
		out.WriteByte(table[(b[0]&0x03)<<4|b[1]>>4])
		if n > 1 {
			out.WriteByte(table[(b[1]&0x0f)<<2|b[2]>>6])
		} else {
			out.WriteByte('=')
		}
		if n > 2 {
			out.WriteByte(table[b[2]&0x3f])
		} else {
			out.WriteByte('=')
		}
	}
	return out.String()
}
