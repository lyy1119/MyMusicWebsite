package api

import (
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func TestValidateAllowedQualities(t *testing.T) {
	cases := []struct {
		name    string
		body    map[string][]string
		wantMsg bool
		want    string
	}{
		{name: "音频子集", body: map[string][]string{"audio": {"hq", "fluent"}}, want: `{"audio":["fluent","hq"]}`},
		{name: "视频别名归一", body: map[string][]string{"video": {"720", "1080p"}}, want: `{"video":["high","medium"]}`},
		{name: "重复值去重", body: map[string][]string{"audio": {"hq", "hq"}}, want: `{"audio":["hq"]}`},
		{name: "空数组等于全禁", body: map[string][]string{"audio": {}}, want: `{"audio":[]}`},
		{name: "未知档位报错", body: map[string][]string{"audio": {"ultra"}}, wantMsg: true},
		{name: "未知类型报错", body: map[string][]string{"cover": {"hq"}}, wantMsg: true},
	}
	for _, c := range cases {
		got, msg := validateAllowedQualities(c.body)
		if c.wantMsg {
			if msg == "" {
				t.Fatalf("%s: 期望报错，实际通过 (%s)", c.name, got)
			}
			continue
		}
		if msg != "" {
			t.Fatalf("%s: 不应报错，实际 %s", c.name, msg)
		}
		if got != c.want {
			t.Fatalf("%s: 期望 %s，实际 %s", c.name, c.want, got)
		}
	}
}

func TestEntryAllowsQuality(t *testing.T) {
	unrestricted := store.Entry{}
	if !entryAllowsQuality(unrestricted, "audio", "hires") || !entryAllowsQuality(unrestricted, "video", "original") {
		t.Fatal("未设置白名单时应全部允许")
	}
	if kindRestricted(unrestricted, "audio") {
		t.Fatal("未设置白名单时不应被视为受限")
	}

	restricted := store.Entry{AllowedQualities: `{"audio":["hq","fluent"],"video":["medium"]}`}
	if !entryAllowsQuality(restricted, "audio", "hq") {
		t.Fatal("hq 应允许")
	}
	if entryAllowsQuality(restricted, "audio", "hires") {
		t.Fatal("hires 未列出应拒绝")
	}
	if entryAllowsQuality(restricted, "audio", "lossless") {
		t.Fatal("lossless 未列出应拒绝")
	}
	// 视频别名也要能判断
	if !entryAllowsQuality(restricted, "video", "720") {
		t.Fatal("720 应归一成 medium 并允许")
	}
	if entryAllowsQuality(restricted, "video", "high") {
		t.Fatal("high 未列出应拒绝")
	}

	// 只限制音频时，视频默认仍全部允许
	audioOnly := store.Entry{AllowedQualities: `{"audio":["hq"]}`}
	if !entryAllowsQuality(audioOnly, "video", "original") {
		t.Fatal("未列出的类型应视为不限制")
	}

	// 空数组 = 该类型全部禁止
	banned := store.Entry{AllowedQualities: `{"audio":[]}`}
	if entryAllowsQuality(banned, "audio", "hq") {
		t.Fatal("空白名单应禁止所有音频档位")
	}

	// 脏数据视为不限制
	if !entryAllowsQuality(store.Entry{AllowedQualities: "not-json"}, "audio", "hires") {
		t.Fatal("解析失败时应退回不限制")
	}
}

// TestStreamRejectsDisallowedQuality 验证后端严格拦截：直接请求被关掉的档位返回 403。
func TestStreamRejectsDisallowedQuality(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-q", "qowner", "q@example.com", "user", "pass12345")

	file := env.mkFile("file-q", "sha-q", "audio", "audio/mpeg")
	if err := writeMediaFile(env, file.StoragePath, 2048); err != nil {
		t.Fatalf("写媒体文件: %v", err)
	}
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-q", Kind: "song", Title: "画质白名单", OwnerID: owner.ID,
		Visibility: "global", Status: "ready", AllowedQualities: `{"audio":["fluent"]}`,
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// hq 不在白名单 → 403
	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?kind=audio&quality=hq", nil, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("hq 应被拒绝，实际 %d", rec.Code)
	}

	// 未列出的档位同样 403（防止自动码率绕过）
	for _, q := range []string{"hires", "lossless", "lossless_ogg"} {
		rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?kind=audio&quality="+q, nil, "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s 应被拒绝，实际 %d", q, rec.Code)
		}
	}

	// 非法 kind → 422
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?kind=cover", nil, ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法 kind 应 422，实际 %d", rec.Code)
	}
}

// TestPatchAllowedQualities 验证 PATCH 写入白名单、非法值 422、null 清除限制。
func TestPatchAllowedQualities(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-aq", "aqowner", "aq@example.com", "user", "pass12345")
	tok := env.login("aqowner", "pass12345")

	file := env.mkFile("file-aq", "sha-aq", "audio", "audio/mpeg")
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-aq", Kind: "song", Title: "白名单 PATCH", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID, map[string]any{
		"allowed_qualities": map[string]any{"audio": []string{"hq"}},
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("写入白名单应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view := decodeJSONBody(t, rec.Body.Bytes())
	allowed, _ := view["allowed_qualities"].(map[string]any)
	if allowed == nil {
		t.Fatalf("视图应返回 allowed_qualities: %v", view["allowed_qualities"])
	}
	audio, _ := allowed["audio"].([]any)
	if len(audio) != 1 || audio[0] != "hq" {
		t.Fatalf("白名单内容不符: %v", allowed)
	}

	// 非法档位
	rec = env.do(http.MethodPatch, "/api/media/entries/"+entry.ID, map[string]any{
		"allowed_qualities": map[string]any{"audio": []string{"ultra"}},
	}, tok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法档位应 422，实际 %d", rec.Code)
	}

	// 传空对象 {} 清除限制 → 视图回落为 null
	rec = env.do(http.MethodPatch, "/api/media/entries/"+entry.ID, map[string]any{
		"allowed_qualities": map[string]any{},
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("清除限制应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view = decodeJSONBody(t, rec.Body.Bytes())
	if view["allowed_qualities"] != nil {
		t.Fatalf("清除后应为 null，实际 %v", view["allowed_qualities"])
	}
}
