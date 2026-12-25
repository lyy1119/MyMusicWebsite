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
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("未开启下载时匿名应 403，实际 %d", rec.Code)
	}
	// 所有者始终可以下
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, tok); rec.Code != http.StatusOK {
		t.Fatalf("所有者应可下载，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 开启后匿名可下
	if rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"downloadable": true}, tok); rec.Code != http.StatusOK {
		t.Fatalf("开启下载应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, "")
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
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, ""); rec.Code != http.StatusUnauthorized {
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
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("匿名应 401，实际 %d", rec.Code)
	}
	// 查询参数带令牌（浏览器的下载导航）→ 200
	rec := env.do(http.MethodGet,
		"/api/media/entries/"+entry.ID+"/download?quality=original&access_token="+url.QueryEscape(tok), nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("带 access_token 的下载应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 1024 {
		t.Fatalf("下载内容应为 1024 字节，实际 %d", rec.Body.Len())
	}
	// Authorization 头依然有效（API 客户端路径不受影响）
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, tok); rec.Code != http.StatusOK {
		t.Fatalf("用请求头认证应 200，实际 %d", rec.Code)
	}
}

// TestOwnerBypassesDownloadRestrictions 验证上传者/管理员始终能下载自己条目的任意码率，
// 不受「未开放下载」与「画质白名单」限制。
func TestOwnerBypassesDownloadRestrictions(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-own", "ownuser", "own@example.com", "user", "pass12345")
	tok := env.login("ownuser", "pass12345")
	env.mkUser("u-oth", "othuser", "oth@example.com", "user", "pass12345")
	otherTok := env.login("othuser", "pass12345")

	file := env.mkFile("file-own", "sha-own", "audio", "audio/mpeg")
	if err := writeMediaFile(env, file.StoragePath, 512); err != nil {
		t.Fatalf("写媒体文件: %v", err)
	}
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-own", Kind: "song", Title: "自己的条目", OwnerID: owner.ID,
		Visibility: "private", Status: "ready", Downloadable: false,
		AllowedQualities: `{"audio":["fluent"]}`,
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 上传者：未开下载 + original 不在白名单 + 私有 → 仍然可以下
	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("上传者应可下载，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 512 {
		t.Fatalf("内容长度应为 512，实际 %d", rec.Body.Len())
	}

	// 其他人：私有 + 未开下载 → 拒绝
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/download?quality=original", nil, otherTok); rec.Code != http.StatusForbidden {
		t.Fatalf("他人应被拒绝，实际 %d", rec.Code)
	}
}

// TestLyricDownload 验证歌词文件下载：上传者始终可下，其他人仅限公开歌词。
func TestLyricDownload(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-ly", "lyowner", "ly@example.com", "user", "pass12345")
	tok := env.login("lyowner", "pass12345")
	env.mkUser("u-ly2", "lyother", "ly2@example.com", "user", "pass12345")
	otherTok := env.login("lyother", "pass12345")

	file := env.mkFile("file-ly", "sha-ly", "lyrics", "text/plain")
	if err := writeMediaFile(env, file.StoragePath, 128); err != nil {
		t.Fatalf("写歌词文件: %v", err)
	}
	lyric, err := env.st.CreateLyric(t.Context(), store.Lyric{
		ID: "ly-1", OwnerID: owner.ID, FileID: file.ID,
		Name: "某歌.lrc", Visibility: "private", Encoding: "auto",
	})
	if err != nil {
		t.Fatalf("create lyric: %v", err)
	}

	// 上传者：私有也能下
	rec := env.do(http.MethodGet, "/api/lyrics/"+lyric.ID+"/download", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("上传者应可下载歌词，实际 %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("应作为附件下载: %q", rec.Header().Get("Content-Disposition"))
	}

	// 其他人：私有 → 403
	if rec := env.do(http.MethodGet, "/api/lyrics/"+lyric.ID+"/download", nil, otherTok); rec.Code != http.StatusForbidden {
		t.Fatalf("他人下载私有歌词应 403，实际 %d", rec.Code)
	}
	// 匿名：401
	if rec := env.do(http.MethodGet, "/api/lyrics/"+lyric.ID+"/download", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("匿名下载私有歌词应 401，实际 %d", rec.Code)
	}

	// 改成公开后，其他人可以下
	vis := "public"
	if _, err := env.st.UpdateLyric(t.Context(), lyric.ID, nil, &vis, nil); err != nil {
		t.Fatalf("update lyric: %v", err)
	}
	if rec := env.do(http.MethodGet, "/api/lyrics/"+lyric.ID+"/download", nil, otherTok); rec.Code != http.StatusOK {
		t.Fatalf("公开歌词他人应可下载，实际 %d", rec.Code)
	}
}
