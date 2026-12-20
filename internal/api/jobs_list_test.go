package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestAdminListJobsShowsDetails 验证任务列表会带上「内容/条目/源文件」这些展示信息。
func TestAdminListJobsShowsDetails(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-jl", "jluser", "jl@example.com", "user", "pass12345")
	_ = env.mkUser("u-jl-admin", "jladmin", "jladmin@example.com", "admin", "pass12345")
	tok := env.login("jladmin", "pass12345")

	name := "Take Me Out.mp3"
	bitrate := int64(320)
	codec := "mp3"
	file, err := env.st.CreateFile(context.Background(), store.File{
		ID: "f-jl", SHA256: "sha-jl", SizeBytes: 9000000, MimeType: "audio/mpeg", Kind: "audio",
		StoragePath: "ab/f-jl", OriginalName: &name, BitrateKbps: &bitrate, Codec: &codec,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-jl", Kind: "song", Title: "Take Me Out", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	env.srv.enqueueTranscodeForce(context.Background(), entry.ID, file.ID, true, "audio_standard")

	page := decodeJSONBody(t, env.do(http.MethodGet, "/api/admin/jobs", nil, tok).Body.Bytes())
	items := page["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("应只有 1 条任务，实际 %d", len(items))
	}
	job := items[0].(map[string]any)
	checks := map[string]any{
		"variant":       "audio_standard",
		"variant_label": "标准（192k）",
		"entry_title":   "Take Me Out",
		"entry_kind":    "song",
		"file_name":     "Take Me Out.mp3",
		"file_codec":    "mp3",
		"force":         true,
	}
	for key, want := range checks {
		if got := job[key]; got != want {
			t.Fatalf("%s = %v，期望 %v（整条：%v）", key, got, want, job)
		}
	}
	if job["file_bitrate_kbps"] != float64(320) {
		t.Fatalf("file_bitrate_kbps = %v", job["file_bitrate_kbps"])
	}
	if job["target_quality"] != "standard" {
		t.Fatalf("target_quality = %v", job["target_quality"])
	}
}
