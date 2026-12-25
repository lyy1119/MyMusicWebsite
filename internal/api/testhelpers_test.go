package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/auth"
	"github.com/lyy1119/MyMusicWebsite/internal/cache"
	"github.com/lyy1119/MyMusicWebsite/internal/config"
	"github.com/lyy1119/MyMusicWebsite/internal/mail"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// testEnv 是一套最小可用的 API 运行环境（临时库 + 内存 KV + 真实路由）。
type testEnv struct {
	t       *testing.T
	srv     *Server
	st      *store.Store
	kv      cache.KV
	authSvc *auth.Service
	handler http.Handler
	logBuf  *bytes.Buffer
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	kv, err := cache.New("")
	if err != nil {
		t.Fatalf("cache: %v", err)
	}
	t.Cleanup(func() { _ = kv.Close() })

	logBuf := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logBuf, &slog.HandlerOptions{Level: slog.LevelError}))

	cfg := config.Config{
		Addr:         ":0",
		DBPath:       filepath.Join(dir, "api.db"),
		MediaRoot:    filepath.Join(dir, "media"),
		JWTSecret:    []byte("test-secret"),
		AdminOrigins: nil,
		DevMode:      true,
		AdminDist:    filepath.Join(dir, "admin-dist"),
		WebDist:      filepath.Join(dir, "web-dist"),
	}
	if err := os.MkdirAll(cfg.MediaRoot, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}

	authSvc := auth.New(kv, cfg.JWTSecret, true)
	srv, err := New(cfg, st, kv, authSvc, mail.New("", 0, "", "", ""), logger)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}

	t.Cleanup(srv.gainTasks.Wait)
	return &testEnv{
		t: t, srv: srv, st: st, kv: kv, authSvc: authSvc,
		handler: srv.Handler(), logBuf: logBuf,
	}
}

// mkUser 建一个用户；password 为空表示未设置密码。
func (e *testEnv) mkUser(id, handle, email, role, password string) store.User {
	e.t.Helper()
	hash := ""
	if password != "" {
		h, err := auth.HashPassword(password)
		if err != nil {
			e.t.Fatalf("hash password: %v", err)
		}
		hash = h
	}
	limit := int64(-1)
	if role == "audience" {
		limit = 0 // 听众不允许上传（表上有 CHECK 约束）
	}
	u, err := e.st.CreateUser(context.Background(), store.User{
		ID: id, Handle: handle, Email: email, Role: role, Status: "active",
		UploadLimitBytes: limit,
	}, hash)
	if err != nil {
		e.t.Fatalf("create user: %v", err)
	}
	return u
}

// login 走真实登录接口拿 access token。
func (e *testEnv) login(identity, password string) string {
	e.t.Helper()
	body := map[string]string{"type": "password", "identity": identity, "credential": password}
	rec := e.do(http.MethodPost, "/api/auth/login", body, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("登录失败: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		e.t.Fatalf("解析登录响应: %v", err)
	}
	return resp.AccessToken
}

// do 发一个 JSON 请求，token 可空。
func (e *testEnv) do(method, path string, body any, token string) *httptest.ResponseRecorder {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// mkFile 建一条物理文件记录（不落盘）。
func (e *testEnv) mkFile(id, sha, kind, mime string) store.File {
	e.t.Helper()
	f, err := e.st.CreateFile(context.Background(), store.File{
		ID: id, SHA256: sha, SizeBytes: 1024, MimeType: mime, Kind: kind,
		StoragePath: "ab/" + id,
	})
	if err != nil {
		e.t.Fatalf("create file: %v", err)
	}
	return f
}

func decodeJSONBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("解析 JSON 失败: %v (%s)", err, string(body))
	}
	return out
}

func containsString(s, sub string) bool { return strings.Contains(s, sub) }
