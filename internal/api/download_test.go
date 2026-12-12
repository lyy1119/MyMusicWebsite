package api

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestDownloadPermissionAndHeaders 验证下载开关、可见性与响应头。
func TestDownloadPermissionAndHeaders(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-dl", "dlowner", "dl@example.com", "user", "pass12345")
	tok := env.login("dlowner", "pass12345")

	file := env.mkFile("file-dl", "sha-dl", "audio", "audio/mpeg")
	// 造一个真实的待下载文件
	if err := writeMediaFile(env, file.StoragePath, 4096); err != nil {
		t.Fatalf("写媒体文件: %v", err)
	}
	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-dl", Kind: "song", Title: "下载测试", Artist: strPtrOf("作者B"),
		OwnerID: owner.ID, Visibility: "global", Status: "ready",
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 默认关闭：陌生人（未登录）不能下
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=hq", nil, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("未开启下载时匿名应 403，实际 %d", rec.Code)
	}
	// 所有者始终可以下
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=hq", nil, tok); rec.Code != http.StatusOK {
		t.Fatalf("所有者应可下载，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 开启后匿名可下
	if rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"downloadable": true}, tok); rec.Code != http.StatusOK {
		t.Fatalf("开启下载应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=hq", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("开启后匿名应可下载，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 4096 {
		t.Fatalf("下载内容长度应为 4096，实际 %d", rec.Body.Len())
	}

	// Content-Disposition 同时含 ASCII 回退名与 RFC 5987 的 UTF-8 名
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("应声明为附件下载: %q", cd)
	}
	if !strings.Contains(cd, "filename*=UTF-8''") {
		t.Fatalf("应包含 UTF-8 文件名: %q", cd)
	}
	if !strings.Contains(cd, "%E4%B8%8B%E8%BD%BD") { // 「下载」的 UTF-8 百分号编码
		t.Fatalf("中文标题应被百分号编码: %q", cd)
	}

	// 未知码率 404
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=nope", nil, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("未知码率应 404，实际 %d", rec.Code)
	}
	// 私有条目：他人即便开下载也 403
	if rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"visibility": "private"}, tok); rec.Code != http.StatusOK {
		t.Fatalf("改为私有应 200，实际 %d", rec.Code)
	}
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=hq", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("私有条目匿名下载应 401，实际 %d", rec.Code)
	}
}

// writeMediaFile 在 MediaRoot 下写一个指定大小的文件。
func writeMediaFile(env *testEnv, rel string, size int) error {
	abs := filepath.Join(env.srv.cfg.MediaRoot, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return os.WriteFile(abs, make([]byte, size), 0o644)
}

func strPtrOf(v string) *string { return &v }

// TestDownloadAcceptsAccessTokenQuery 验证下载链接可以用 ?access_token= 认证。
//
// 浏览器点下载是「直接导航到 URL」，不会带 Authorization 头；
// 前端把 access_token 放在查询串里，服务端必须认，否则会变成 401 错误页。
func TestDownloadAcceptsAccessTokenQuery(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-dlq", "dlqowner", "dlq@example.com", "user", "pass12345")
	tok := env.login("dlqowner", "pass12345")

	file := env.mkFile("file-dlq", "sha-dlq", "audio", "audio/mpeg")
	if err := writeMediaFile(env, file.StoragePath, 1024); err != nil {
		t.Fatalf("写媒体文件: %v", err)
	}
	// 私有条目 + 未开放下载：只有所有者本人通过查询令牌才能下
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-dlq", Kind: "song", Title: "私有下载", OwnerID: owner.ID,
		Visibility: "private", Status: "ready", Downloadable: true,
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 不带令牌 → 401
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=hq", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("匿名应 401，实际 %d", rec.Code)
	}
	// 查询参数带令牌（浏览器的下载导航）→ 200
	rec := env.do(http.MethodGet,
		"/api/media/entries/"+entry.ID+"/download?quality=hq&access_token="+url.QueryEscape(tok), nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("带 access_token 的下载应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 1024 {
		t.Fatalf("下载内容应为 1024 字节，实际 %d", rec.Body.Len())
	}
	// Authorization 头依然有效（API 客户端路径不受影响）
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=hq", nil, tok); rec.Code != http.StatusOK {
		t.Fatalf("用请求头认证应 200，实际 %d", rec.Code)
	}
}
