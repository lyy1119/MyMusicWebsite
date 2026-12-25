package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
	"github.com/lyy1119/MyMusicWebsite/internal/stream"
)

func TestStreamSettings(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-stream", "streamadmin", "stream@example.com", "admin", "pass12345")
	tok := env.login("streamadmin", "pass12345")
	const endpoint = "/api/admin/settings"
	settings := decodeJSONBody(t, env.do("GET", endpoint, nil, tok).Body.Bytes())
	duration, bitrate := int64(10000), int64(128)
	f := store.File{Kind: "audio", DurationMS: &duration, BitrateKbps: &bitrate}
	check := func(want stream.Policy) {
		t.Helper()
		if got := streamPolicy(settings, f, 400000); got != want {
			t.Fatalf("policy %+v want %+v", got, want)
		}
	}
	check(stream.Policy{Burst: 400000, BytesPerSecond: 48000})
	f.Kind = "video"
	check(stream.Policy{Burst: 200000, BytesPerSecond: 60000})
	f.DurationMS = nil
	check(stream.Policy{Burst: 80000, BytesPerSecond: 24000})
	f.BitrateKbps = nil
	check(stream.Policy{})
	for key, v := range map[string]any{audioBurst: 0, videoBurst: 1.5, audioRate: 0.99, videoRate: 5.1, "stream_limit_enabled": 1} {
		if rec := env.do("PATCH", endpoint, map[string]any{key: v}, tok); rec.Code != 422 {
			t.Fatalf("%s: %d", key, rec.Code)
		}
	}
	patch := map[string]any{audioBurst: 1, videoBurst: 60, audioRate: 1, videoRate: 5, "stream_limit_enabled": false}
	if rec := env.do("PATCH", endpoint, patch, tok); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	settings = decodeJSONBody(t, env.do("GET", endpoint, nil, tok).Body.Bytes())
	f.DurationMS = &duration
	check(stream.Policy{})
	settings["stream_limit_enabled"] = true
	check(stream.Policy{Burst: 2400000, BytesPerSecond: 200000})
}

func TestPlaybackRangePacing(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-pace", "paceowner", "pace@example.com", "user", "pass12345")
	duration := int64(12000)
	f, err := env.st.CreateFile(t.Context(), store.File{
		ID: "f-pace", SHA256: "sha-pace", SizeBytes: 120000, MimeType: "audio/mpeg", Kind: "audio", StoragePath: "ab/pace", DurationMS: &duration,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMediaFile(env, f.StoragePath, 120000); err != nil {
		t.Fatal(err)
	}
	_, err = env.st.CreateEntry(t.Context(), store.Entry{ID: "e-pace", Kind: "song", Title: "播放限速", OwnerID: owner.ID, Visibility: "global", Status: "ready", Downloadable: true},
		[]store.NewRelation{{FileID: f.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "transcoded"}})
	if err != nil {
		t.Fatal(err)
	}
	const base = "/api/media/entries/e-pace/"
	get := func(path, span string, size int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, base+path+"?quality=hq", nil)
		req.Header.Set("Range", "bytes="+span)
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, req)
		if rec.Code != 206 || rec.Body.Len() != size || rec.Header().Get("Content-Range") != "bytes "+span+"/120000" {
			t.Fatalf("%s: %d %v %d", path, rec.Code, rec.Header(), rec.Body.Len())
		}
	}
	// 首次消耗完整 10 秒额度，后续只读 0.24 秒音频，应再等约 0.2 秒。
	start := time.Now()
	get("stream", "0-99999", 100000)
	get("stream", "100000-102399", 2400)
	if elapsed := time.Since(start); elapsed < 190*time.Millisecond {
		t.Fatalf("Range 未共享限速: %v", elapsed)
	}
	// 完整文件超过起播额度，若误用了播放节流，至少会耗时 1.66 秒。
	start = time.Now()
	get("download", "0-119999", 120000)
	if _, err := env.st.UpdateSettings(t.Context(), map[string]any{"stream_limit_enabled": false}, ""); err != nil {
		t.Fatal(err)
	}
	get("stream", "0-119999", 120000)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("下载或关闭后的播放仍被限速: %v", elapsed)
	}
}
