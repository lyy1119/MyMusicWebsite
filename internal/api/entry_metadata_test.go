package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func TestEntryDurationAcrossViews(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	owner := env.mkUser("duration-owner", "durationuser", "duration@example.com", "user", "pass12345")
	token := env.login("durationuser", "pass12345")
	file := func(id, kind string, ms int64) string {
		t.Helper()
		_, err := env.st.CreateFile(ctx, store.File{ID: id, SHA256: "sha-" + id, SizeBytes: 1024, Kind: kind, MimeType: kind + "/mp4", StoragePath: "ab/" + id, DurationMS: &ms})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	entry := func(id, kind string, rels ...store.NewRelation) {
		t.Helper()
		_, err := env.st.CreateEntry(ctx, store.Entry{ID: id, Kind: kind, Title: id, OwnerID: owner.ID, Visibility: "global", Status: "ready"}, rels)
		if err != nil {
			t.Fatal(err)
		}
	}
	entry("song", "song", store.NewRelation{FileID: file("source", "audio", 217456), Role: "audio", Source: "upload", Quality: "hq", IsPrimary: true},
		store.NewRelation{FileID: file("copy", "audio", 220000), Role: "audio", Source: "transcoded", Quality: "standard"})
	entry("mv", "mv", store.NewRelation{FileID: file("sound", "audio", 90000), Role: "audio", Source: "extracted", Quality: "hq"},
		store.NewRelation{FileID: file("movie", "video", 230900), Role: "video", Source: "upload", IsPrimary: true},
		store.NewRelation{FileID: file("preview", "video", 235000), Role: "video_web", Source: "transcoded"})
	env.mkEntry("unknown", owner.ID, "unknown", "global")
	if err := env.st.LinkEntryMV(ctx, "song", "mv"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.CreatePlaylist(ctx, store.Playlist{ID: "list", Name: "test", OwnerID: owner.ID, Kind: "normal"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.AddPlaylistItem(ctx, "list", "song", owner.ID, nil); err != nil {
		t.Fatal(err)
	}
	get := func(path string) map[string]any {
		t.Helper()
		rec := env.do(http.MethodGet, path, nil, token)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		return decodeJSONBody(t, rec.Body.Bytes())
	}
	check := func(where string, item map[string]any, want any) {
		t.Helper()
		if got, ok := item["duration_ms"]; !ok || got != want {
			t.Errorf("%s duration_ms=%v present=%t want %v", where, got, ok, want)
		}
	}
	const base = "/api/media/entries"
	want := map[string]any{"song": float64(217456), "mv": float64(230900), "unknown": nil}
	items := get(base)["items"].([]any)
	if len(items) != len(want) {
		t.Fatalf("got %d entries", len(items))
	}
	for _, v := range items {
		item := v.(map[string]any)
		id := item["id"].(string)
		check("list/"+id, item, want[id])
		detail := get(base + "/" + id)
		check("detail/"+id, detail, want[id])
		if id == "song" {
			check("linked", detail["linked_mvs"].([]any)[0].(map[string]any), want["mv"])
		}
	}
	check("mvs", get(base + "/song/mvs")["items"].([]any)[0].(map[string]any), want["mv"])
	check("playlist", get("/api/playlists/list")["items"].([]any)[0].(map[string]any)["entry"].(map[string]any), want["song"])
	for id, sec := range map[string]int64{"song": 217, "mv": 230, "unknown": 0} {
		for _, prefix := range []string{"/play/", "/entry/"} {
			path := prefix + id
			meta, ok := env.srv.metadataForPath(httptest.NewRequest("GET", path, nil), path)
			if !ok || meta.DurationSec != sec {
				t.Errorf("%s duration=%d want %d", path, meta.DurationSec, sec)
			}
		}
	}
}
