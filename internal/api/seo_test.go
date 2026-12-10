package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestInjectMetadata 验证标题/描述/社交卡片与 JSON-LD 的注入结果。
func TestInjectMetadata(t *testing.T) {
	page := `<!doctype html><html><head><title>个人音乐站</title>` +
		`<meta name="description" content="默认描述" /><!--seo--></head><body></body></html>`

	meta := seoMetadata{
		Title:       "远旅休憩中的邂逅",
		Description: "远旅休憩中的邂逅 - 冷鸢yousa · 3:37｜个人音乐站",
		Canonical:   "https://music.example.com/entry/abc",
		ImageURL:    "https://music.example.com/api/media/entries/abc/cover?size=large",
		ImageSmall:  "https://music.example.com/api/media/entries/abc/cover?size=small",
		Kind:        "song",
		Artist:      "冷鸢yousa",
		Album:       "折纸信笺",
		DurationSec: 217,
	}
	out := injectMetadata(page, meta)

	for _, want := range []string{
		"<title>远旅休憩中的邂逅 · 冷鸢yousa - 个人音乐站</title>",
		`<meta name="description" content="远旅休憩中的邂逅 - 冷鸢yousa · 3:37｜个人音乐站" />`,
		`<meta property="og:type" content="music.song" />`,
		`<meta property="og:image" content="https://music.example.com/api/media/entries/abc/cover?size=large" />`,
		`<link rel="image_src" href="https://music.example.com/api/media/entries/abc/cover?size=small" />`,
		`<meta property="music:album" content="折纸信笺" />`,
		`<meta property="music:duration" content="217" />`,
		`"@type":"MusicRecording"`,
		`"duration":"PT217S"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("注入结果缺少 %q\n---\n%s", want, out)
		}
	}
	// 占位注释应被替换掉
	if strings.Contains(out, seoMark) {
		t.Fatal("占位注释应被替换")
	}
}

// TestInjectMetadataEscapes 验证标题里的特殊字符不会破坏 HTML / JSON-LD。
func TestInjectMetadataEscapes(t *testing.T) {
	page := `<html><head><title>x</title><meta name="description" content="y"><!--seo--></head></html>`
	out := injectMetadata(page, seoMetadata{
		Title:       `<script>alert("x")</script> & 歌`,
		Description: `a & b < c`,
		Canonical:   "https://h/entry/1",
		ImageURL:    "https://h/img-large",
		ImageSmall:  "https://h/img-small",
		Kind:        "song",
	})
	if strings.Contains(out, `<script>alert`) {
		t.Fatalf("标题里的脚本应被转义: %s", out)
	}
	if strings.Contains(out, "</script><script>") {
		t.Fatalf("JSON-LD 不应被提前闭合: %s", out)
	}
	if !strings.Contains(out, "&amp;") {
		t.Fatalf("HTML 特殊字符应被转义: %s", out)
	}
}

// TestMetadataForPathVisibility 验证只有公开条目才会生成富元数据。
func TestMetadataForPathVisibility(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-seo", "seoowner", "seo@example.com", "user", "pass12345")

	global := env.mkEntry("e-seo-g", owner.ID, "公开曲目", "global")
	private := env.mkEntry("e-seo-p", owner.ID, "私有曲目", "private")
	shared := env.mkEntry("e-seo-s", owner.ID, "共享曲目", "shared")

	reqFor := func(path string) *http.Request {
		return httptest.NewRequest(http.MethodGet, "https://music.example.com"+path, nil)
	}

	meta, ok := env.srv.metadataForPath(reqFor("/entry/"+global.ID), "/entry/"+global.ID)
	if !ok {
		t.Fatal("公开条目应生成元数据")
	}
	if meta.Title != "公开曲目" || !strings.HasPrefix(meta.ImageURL, "https://music.example.com/api/") {
		t.Fatalf("元数据不符: %+v", meta)
	}
	if !strings.Contains(meta.ImageSmall, "size=small") {
		t.Fatalf("应包含 64x64 小图地址: %s", meta.ImageSmall)
	}

	for _, e := range []struct {
		name string
		id   string
	}{{"private", private.ID}, {"shared", shared.ID}} {
		if _, ok := env.srv.metadataForPath(reqFor("/entry/"+e.id), "/entry/"+e.id); ok {
			t.Fatalf("%s 条目不应生成富元数据（会泄露标题）", e.name)
		}
	}

	// 播放页路由同样生效
	if _, ok := env.srv.metadataForPath(reqFor("/play/"+global.ID), "/play/"+global.ID); !ok {
		t.Fatal("播放页应生成元数据")
	}
	// 非条目路由不生成
	if _, ok := env.srv.metadataForPath(reqFor("/songs"), "/songs"); ok {
		t.Fatal("列表页不应生成条目元数据")
	}
}

// TestAbsoluteBaseURL 验证反向代理下的站点根地址推导。
func TestAbsoluteBaseURL(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://internal:8080/entry/x", nil)
	req.Host = "internal:8080"
	if got := absoluteBaseURL(req); got != "http://internal:8080" {
		t.Fatalf("默认地址不符: %s", got)
	}

	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "music.example.com")
	if got := absoluteBaseURL(req); got != "https://music.example.com" {
		t.Fatalf("代理头未生效: %s", got)
	}
}

// TestFormatDurationCN 验证时长文案。
func TestFormatDurationCN(t *testing.T) {
	cases := map[int64]string{0: "", 9: "0:9", 65: "1:5", 217: "3:37"}
	for in, want := range cases {
		if got := formatDurationCN(in); got != want {
			t.Fatalf("formatDurationCN(%d)=%q，期望 %q", in, got, want)
		}
	}
}
