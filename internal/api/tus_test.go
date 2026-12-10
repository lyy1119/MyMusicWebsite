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

// TestTusPatchViaPostOverride 验证 POST + X-HTTP-Method-Override: PATCH 与 PATCH 等价，
// 用于绕过会拦截 PATCH 的反向代理 / WAF。
func TestTusPatchViaPostOverride(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-tus4", "tususer4", "tus4@example.com", "user", "pass12345")
	tok := env.login("tususer4", "pass12345")

	body := bytes.Repeat([]byte("q"), 1024)
	rec := env.tusRequest(http.MethodPost, "/api/media/uploads", nil, tok, map[string]string{
		"Upload-Length":   "2048",
		"Upload-Metadata": "filename " + b64("override.mp3") + ",kind_hint " + b64("audio"),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建会话应 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	path := strings.TrimPrefix(rec.Header().Get("Location"), "http://example.com")

	// 用 POST + 覆盖头写入第一段
	rec = env.tusRequest(http.MethodPost, path, body, tok, map[string]string{
		"Upload-Offset":          "0",
		"Content-Type":           "application/offset+octet-stream",
		"X-HTTP-Method-Override": "PATCH",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST 覆盖 PATCH 应 204，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Upload-Offset"); got != "1024" {
		t.Fatalf("返回偏移应为 1024，实际 %s", got)
	}

	// HEAD 应反映真实进度
	rec = env.tusRequest(http.MethodHead, path, nil, tok, nil)
	if got := rec.Header().Get("Upload-Offset"); got != "1024" {
		t.Fatalf("HEAD 偏移应为 1024，实际 %s", got)
	}

	// 第二段用普通 PATCH，两种方式可混用
	rec = env.tusRequest(http.MethodPatch, path, body, tok, map[string]string{
		"Upload-Offset": "1024",
		"Content-Type":  "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("第二段 PATCH 应 204，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 不允许覆盖成非 PATCH
	rec = env.tusRequest(http.MethodPost, path, nil, tok, map[string]string{
		"X-HTTP-Method-Override": "DELETE",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法覆盖应 400，实际 %d", rec.Code)
	}
}

// TestTusLocationUsesForwardedProto 验证反向代理下返回的上传地址使用 HTTPS。
// 曾经的 bug：站点在 Caddy 后面走 https，后端却生成 http:// 的 Location，
// 浏览器把后续分片请求当作混合内容直接拦掉（服务端一条日志都收不到）。
func TestTusLocationUsesForwardedProto(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-tus5", "tususer5", "tus5@example.com", "user", "pass12345")
	tok := env.login("tususer5", "pass12345")

	cases := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{
			name: "X-Forwarded-Proto=https",
			headers: map[string]string{
				"X-Forwarded-Proto": "https",
				"X-Forwarded-Host":  "mmw.example.com",
			},
			want: "https://mmw.example.com/api/media/uploads/",
		},
		{
			name:    "无代理头时保持请求协议",
			headers: nil,
			want:    "http://example.com/api/media/uploads/",
		},
	}

	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/media/uploads", nil)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", "1024")
		req.Header.Set("Upload-Metadata", "filename "+b64("x.mp3"))
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		rr := httptest.NewRecorder()
		env.handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusCreated {
			t.Fatalf("%s: 创建会话应 201，实际 %d %s", c.name, rr.Code, rr.Body.String())
		}
		loc := rr.Header().Get("Location")
		if !strings.HasPrefix(loc, c.want) {
			t.Fatalf("%s: Location 应以 %q 开头，实际 %q", c.name, c.want, loc)
		}
	}
}
