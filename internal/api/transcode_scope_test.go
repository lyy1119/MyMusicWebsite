package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 用假的 ffmpeg/ffprobe 验证：带 ids 的「强制重转」只作用于所选条目，且不带 ids 会被拒绝。
func TestForceTranscodeScopedToSelectedEntries(t *testing.T) {
	dir := t.TempDir()
	ffmpeg := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake ffmpeg: %v", err)
	}
	ffprobe := filepath.Join(dir, "ffprobe")
	if err := os.WriteFile(ffprobe, []byte("#!/bin/sh\necho '{\"format\":{\"duration\":\"1\"},\"streams\":[]}'\n"), 0o755); err != nil {
		t.Fatalf("write fake ffprobe: %v", err)
	}
	t.Setenv("FFMPEG_PATH", ffmpeg)
	t.Setenv("FFPROBE_PATH", ffprobe)
	if !media.FFmpegAvailable() {
		t.Skip("ffmpeg 路径已在本进程被缓存，跳过（单独 -run 该测试时可执行）")
	}

	env := newTestEnv(t)
	owner := env.mkUser("u-sc", "scuser", "sc@example.com", "user", "pass12345")
	_ = env.mkUser("u-sc-admin", "scadmin", "scadmin@example.com", "admin", "pass12345")
	tok := env.login("scadmin", "pass12345")

	mkEntry := func(entryID, fileID string) {
		bitrate := int64(320)
		codec := "mp3"
		file, err := env.st.CreateFile(context.Background(), store.File{
			ID: fileID, SHA256: "sha-" + fileID, SizeBytes: 1024, MimeType: "audio/mpeg", Kind: "audio",
			StoragePath: "ab/" + fileID, BitrateKbps: &bitrate, Codec: &codec,
		})
		if err != nil {
			t.Fatalf("create file: %v", err)
		}
		if _, err := env.st.CreateEntry(context.Background(), store.Entry{
			ID: entryID, Kind: "song", Title: "歌曲 " + entryID, OwnerID: owner.ID,
			Visibility: "global", Status: "ready",
		}, []store.NewRelation{
			{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
		}); err != nil {
			t.Fatalf("create entry: %v", err)
		}
	}
	mkEntry("e-sel", "f-sel")
	mkEntry("e-other", "f-other")

	// 不带 ids 的强制重转被拒绝
	rec := env.do(http.MethodPost, "/api/admin/maintenance/transcode?force=1", nil, tok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("不带 ids 的强制重转应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 带 ids：只处理 e-sel
	rec = env.do(http.MethodPost, "/api/admin/maintenance/transcode?force=1",
		map[string]any{"ids": []string{"e-sel"}}, tok)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("带 ids 的强制重转应 202，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["entries"] != float64(1) {
		t.Fatalf("应只影响 1 个条目，实际 %v", body["entries"])
	}

	jobs, _, err := env.st.ListJobs(context.Background(), store.JobFilter{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(jobs) != 3 { // e-sel 的 hq 源 → standard + fluent
		t.Fatalf("应只排 3 个任务（e-sel 的阶梯），实际 %d", len(jobs))
	}
	for _, j := range jobs {
		if j.EntryID == nil || *j.EntryID != "e-sel" {
			t.Fatalf("不应给未选条目排任务: %+v", j)
		}
	}
}
