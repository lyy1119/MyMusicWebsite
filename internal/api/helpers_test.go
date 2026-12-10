package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func TestBearerToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	if tok, dup := bearerToken(req); tok != "" || dup {
		t.Fatalf("无头应返回空: %q %v", tok, dup)
	}

	req.Header.Set("Authorization", "Bearer abc123")
	if tok, dup := bearerToken(req); tok != "abc123" || dup {
		t.Fatalf("解析不符: %q %v", tok, dup)
	}

	req.Header.Set("Authorization", "bearer lower")
	if tok, _ := bearerToken(req); tok != "lower" {
		t.Fatalf("应容忍小写 bearer: %q", tok)
	}

	// 重复头（逗号合并）时应取最后一个，并标记 duplicated
	req2 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req2.Header.Add("Authorization", "Bearer first")
	req2.Header.Add("Authorization", "Bearer second")
	tok, dup := bearerToken(req2)
	if tok != "second" || !dup {
		t.Fatalf("重复头应取最后一个并标记: %q %v", tok, dup)
	}

	req3 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req3.Header.Set("Authorization", "Basic xyz")
	if tok, _ := bearerToken(req3); tok != "" {
		t.Fatalf("非 Bearer 应返回空: %q", tok)
	}
}

func TestPaginationBounds(t *testing.T) {
	cases := []struct {
		query string
		page  int
		size  int
	}{
		{"", 1, 20},
		{"?page=3&page_size=50", 3, 50},
		{"?page=0&page_size=0", 1, 20}, // 非法值回退默认
		{"?page=-5", 1, 20},
		{"?page_size=1000", 1, 20}, // 超上限回退默认值
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/x"+c.query, nil)
		page, size := pagination(req, 20)
		if page != c.page || size != c.size {
			t.Fatalf("%q → page=%d size=%d，期望 %d/%d", c.query, page, size, c.page, c.size)
		}
	}
}

func TestNormalizeServeMIME(t *testing.T) {
	cases := map[string]string{
		"audio/x-flac":     "audio/flac",
		"audio/flac":       "audio/flac",
		"audio/x-m4a":      "audio/mp4",
		"video/x-matroska": "video/x-matroska",
		"application/ogg":  "audio/ogg",
	}
	for in, want := range cases {
		if got := normalizeServeMIME(in); got != want {
			t.Fatalf("normalizeServeMIME(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestVideoQualityLabel(t *testing.T) {
	cases := map[int64]any{
		2160: "2160p",
		1440: "1440p",
		1080: "1080p",
		720:  "720p",
		480:  "480p",
		0:    nil,
	}
	for height, want := range cases {
		if got := videoQualityLabel(height); got != want {
			t.Fatalf("videoQualityLabel(%d)=%v，期望 %v", height, got, want)
		}
	}
}

func TestVideoFilePlayable(t *testing.T) {
	codec := "h264"
	hevc := "hevc"
	p := func(s string) *string { return &s }

	ok := store.File{MimeType: "video/mp4", Codec: p(codec)}
	if !videoFilePlayable(ok) {
		t.Fatal("h264 + mp4 应可播")
	}
	if videoFilePlayable(store.File{MimeType: "video/x-matroska", Codec: p(codec)}) {
		t.Fatal("mkv 不应判定为可直接播放")
	}
	if videoFilePlayable(store.File{MimeType: "video/mp4", Codec: p(hevc)}) {
		t.Fatal("hevc 不应判定为可直接播放")
	}
	if videoFilePlayable(store.File{MimeType: "video/mp4"}) {
		t.Fatal("未知编码不应判定为可播")
	}
}

func TestCheckEntryVisible(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	owner := env.mkUser("u-owner", "owner", "owner@example.com", "user", "pass12345")
	other := env.mkUser("u-other", "other", "other@example.com", "user", "pass12345")
	admin := env.mkUser("u-admin2", "admin2", "admin2@example.com", "admin", "pass12345")

	entries := map[string]store.Entry{
		"private": {ID: "e-p", Kind: "song", Title: "p", OwnerID: owner.ID, Visibility: "private"},
		"shared":  {ID: "e-s", Kind: "song", Title: "s", OwnerID: owner.ID, Visibility: "shared"},
		"global":  {ID: "e-g", Kind: "song", Title: "g", OwnerID: owner.ID, Visibility: "global"},
	}

	for name, entry := range entries {
		if err := env.srv.checkEntryVisible(ctx, &owner, entry); err != nil {
			t.Fatalf("所有者应可见 %s: %v", name, err)
		}
		if err := env.srv.checkEntryVisible(ctx, &admin, entry); err != nil {
			t.Fatalf("管理员应可见 %s: %v", name, err)
		}
	}

	if err := env.srv.checkEntryVisible(ctx, &other, entries["private"]); err == nil {
		t.Fatal("他人不应看到私有条目")
	}
	if err := env.srv.checkEntryVisible(ctx, &other, entries["shared"]); err != nil {
		t.Fatalf("登录用户应能看到共享条目: %v", err)
	}
	if err := env.srv.checkEntryVisible(ctx, &other, entries["global"]); err != nil {
		t.Fatalf("登录用户应能看到公开条目: %v", err)
	}

	// 游客：仅 global
	if err := env.srv.checkEntryVisible(ctx, nil, entries["private"]); err == nil {
		t.Fatal("游客不应看到私有条目")
	}
	if err := env.srv.checkEntryVisible(ctx, nil, entries["shared"]); err == nil {
		t.Fatal("游客不应看到共享条目")
	}
	if err := env.srv.checkEntryVisible(ctx, nil, entries["global"]); err != nil {
		t.Fatalf("游客应能看到公开条目: %v", err)
	}
}

func TestGuestAccessToggle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.mkUser("u-admin", "adminx", "adm@example.com", "admin", "pass12345")
	owner := env.mkUser("u-g", "gowner", "g@example.com", "user", "pass12345")
	global := store.Entry{ID: "e-g2", Kind: "song", Title: "g", OwnerID: owner.ID, Visibility: "global"}

	if !env.srv.guestAccessEnabled(ctx) {
		t.Fatal("默认应允许游客访问")
	}

	if _, err := env.st.UpdateSettings(ctx, map[string]any{"guest_access_enabled": false}, "u-admin"); err != nil {
		t.Fatalf("更新设置: %v", err)
	}
	if env.srv.guestAccessEnabled(ctx) {
		t.Fatal("关闭后应不允许游客访问")
	}
	if err := env.srv.checkEntryVisible(ctx, nil, global); err == nil {
		t.Fatal("关闭游客访问后，公开条目也不应对游客可见")
	}
	// 登录用户不受影响
	if err := env.srv.checkEntryVisible(ctx, &owner, global); err != nil {
		t.Fatalf("登录用户应仍可见: %v", err)
	}
}
