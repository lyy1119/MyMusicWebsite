package api

import (
	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
	"testing"
)

func legacySong(t *testing.T) *testEnv {
	t.Helper()
	env := newTestEnv(t)
	owner := env.mkUser("owner", "listener", "listener@example.org", "user", "pass12345")
	for _, id := range []string{"source", "old", "low", "replacement"} {
		f := env.mkFile(id, "sha-"+id, "audio", "audio/ogg")
		if err := writeMediaFile(env, f.StoragePath, 1024); err != nil {
			t.Fatal(err)
		}
	}
	_, err := env.st.CreateEntry(t.Context(), store.Entry{ID: "song", Kind: "song", Title: "旧歌", OwnerID: owner.ID, Visibility: "global", Status: "ready"}, []store.NewRelation{
		{FileID: "source", Role: "audio", Source: "upload", Quality: "hq", IsPrimary: true},
		{FileID: "old", Role: "audio", Source: "transcoded", Quality: "hq"},
		{FileID: "low", Role: "audio", Source: "transcoded", Quality: "fluent"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestPublishVariantKeepsOtherTiers(t *testing.T) {
	env := legacySong(t)
	ctx := t.Context()
	check := func(want string) {
		t.Helper()
		e, err := env.st.GetEntry(ctx, "song")
		if err != nil {
			t.Fatal(err)
		}
		for quality, id := range map[string]string{"original": "source", "hq": want, "fluent": "low"} {
			if r := exactAudioRelation(e, quality); r == nil || r.File.ID != id || derefStr(r.Quality) != quality {
				t.Fatalf("%s 应保留 %s，得到 %+v", quality, id, r)
			}
		}
	}
	if media.FFmpegAvailable() {
		env.mkUser("admin", "manager", "manager@example.org", "admin", "pass12345")
		token := env.login("manager", "pass12345")
		rec := env.do("POST", "/api/admin/maintenance/transcode?force=1", map[string]any{"ids": []string{"song"}}, token)
		if rec.Code != 202 {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	check("old")
	publish := func(src, id string) error {
		return env.st.PublishVariant(ctx, "song", src, store.NewRelation{Role: "audio", Quality: "hq", FileID: id})
	}
	for _, pair := range [][2]string{{"source", "missing"}, {"stale", "replacement"}, {"source", "source"}} {
		if publish(pair[0], pair[1]) == nil {
			t.Fatal("意外发布", pair)
		}
		check("old")
	}
	if err := publish("source", "replacement"); err != nil {
		t.Fatal(err)
	}
	check("replacement")
}

func TestHLSAccessAndReferences(t *testing.T) {
	env := legacySong(t)
	ctx := t.Context()
	for _, id := range []string{"index", "segments", "next"} {
		f := env.mkFile(id, "sha-"+id, "other", "application/octet-stream")
		if err := writeMediaFile(env, f.StoragePath, 1024); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string, want int) {
		t.Helper()
		rec := env.do("GET", "/api/media/entries/song/"+path, nil, "")
		if rec.Code != want {
			t.Fatalf("%s: 得到 %d，预期 %d", path, rec.Code, want)
		}
	}
	get("stream?quality=hq", 200)
	for _, alias := range []string{"original", "source", "raw"} {
		get("stream?quality="+alias, 403)
	}
	if err := env.st.PublishStream(ctx, "song", "source", "segments", "index"); err == nil {
		t.Fatal("原声被封装")
	}
	if err := env.st.PublishStream(ctx, "song", "old", "segments", "index"); err != nil {
		t.Fatal(err)
	}
	if err := env.st.PublishStream(ctx, "song", "old", "next", "missing"); err == nil {
		t.Fatal("清单缺失时覆盖了旧版本")
	}
	for _, asset := range []string{"index.m3u8", "media.m4s"} {
		get("hls/audio/hq/segments/"+asset, 200)
		get("hls/audio/fluent/segments/"+asset, 404)
		get("hls/audio/original/segments/"+asset, 403)
	}
	if err := env.st.PublishStream(ctx, "song", "old", "next", "index"); err != nil {
		t.Fatal(err)
	}
	for id, count := range map[string]int64{"index": 1, "segments": 0, "next": 1} {
		f, err := env.st.GetFile(ctx, id)
		if err != nil || f.RefCount != count {
			t.Fatalf("%s 引用数 %d: %v", id, f.RefCount, err)
		}
	}
	get("hls/audio/hq/segments/media.m4s", 404)
	token := env.login("listener", "pass12345")
	for _, path := range []string{"/api/media/entries", "/api/media/entries/song"} {
		body := decodeJSONBody(t, env.do("GET", path, nil, token).Body.Bytes())
		if items, ok := body["items"].([]any); ok {
			body = items[0].(map[string]any)
		}
		versions, ok := body["hls"].(map[string]any)
		if !ok || len(versions) != 1 || versions["audio:hq"] != "next" {
			t.Fatalf("%s 未返回最新档位映射 %v", path, versions)
		}
	}
	restricted := "{\"audio\":[\"fluent\"]}"
	if _, err := env.st.UpdateEntry(ctx, "song", store.EntryPatch{AllowedQualities: &restricted}); err != nil {
		t.Fatal(err)
	}
	get("hls/audio/hq/next/index.m3u8", 403)
	get("hls/audio/hq/next/media.m4s", 403)
	private, clear := "private", ""
	if _, err := env.st.UpdateEntry(ctx, "song", store.EntryPatch{Visibility: &private, AllowedQualities: &clear}); err != nil {
		t.Fatal(err)
	}
	get("hls/audio/hq/next/index.m3u8", 403)
	get("hls/audio/hq/next/media.m4s", 403)
}

func TestHLSSelection(t *testing.T) {
	env := legacySong(t)
	env.mkUser("admin", "manager", "manager@example.org", "admin", "pass12345")
	admin := env.login("manager", "pass12345")
	post := func(token string, ids ...string) int {
		t.Helper()
		rec := env.do("POST", "/api/admin/maintenance/hls", map[string]any{"ids": ids}, token)
		if rec.Code == 202 {
			body := decodeJSONBody(t, rec.Body.Bytes())
			if body["entries"] != float64(1) || body["queued"] != float64(2) {
				t.Fatal(body)
			}
		}
		return rec.Code
	}
	if post(admin) != 422 || post(env.login("listener", "pass12345"), "song") != 403 {
		t.Fatal("选择或权限校验失败")
	}
	if media.FFmpegAvailable() && post(admin, "song", "song", "unknown") != 202 {
		t.Fatal("入队失败")
	}
}
