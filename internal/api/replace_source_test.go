package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestReplaceSource 验证换源：源关联指向新文件（source=replaced）、旧转码产物被清除、
// 不排任何转码任务（与自动转码开关无关）。
func TestReplaceSource(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-rs", "rsuser", "rs@example.com", "user", "pass12345")
	tok := env.login("rsuser", "pass12345")

	mkAudio := func(id, sha string, bitrate int64) store.File {
		codec := "mp3"
		f, err := env.st.CreateFile(context.Background(), store.File{
			ID: id, SHA256: sha, SizeBytes: 1024, MimeType: "audio/mpeg", Kind: "audio",
			StoragePath: "ab/" + id, BitrateKbps: &bitrate, Codec: &codec, UploadedBy: &owner.ID,
		})
		if err != nil {
			t.Fatalf("create file %s: %v", id, err)
		}
		return f
	}
	oldSrc := mkAudio("f-rs-old", "sha-rs-old", 320)
	newSrc := mkAudio("f-rs-new", "sha-rs-new", 1411) // 无损档
	transcoded := mkAudio("f-rs-tc", "sha-rs-tc", 192)

	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-rs", Kind: "song", Title: "换源测试", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: oldSrc.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
		{FileID: transcoded.ID, Role: "audio", Quality: "standard", Source: "transcoded"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	rec := env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/source",
		map[string]string{"file_id": newSrc.ID}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("换源应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view := decodeJSONBody(t, rec.Body.Bytes())
	// 新的源是 1411kbps（无损），旧的高品质与转码的 standard 应该都不在了
	qualities := view["qualities"].([]any)
	got := map[string]bool{}
	for _, q := range qualities {
		got[q.(string)] = true
	}
	if !got["lossless"] || !got["original"] {
		t.Fatalf("换源后应有 lossless + original，实际 %v", qualities)
	}
	// 旧的转码产物保留（standard 来自旧源），旧源自身的档位（hq）不再存在
	if !got["standard"] {
		t.Fatalf("旧的转码产物 standard 应保留，实际 %v", qualities)
	}
	if got["hq"] {
		t.Fatalf("旧源自身的档位（hq）应被新源替换，实际 %v", qualities)
	}
	// 新源关联标记为原声（original_quality=true），source=replaced
	found := false
	for _, r := range view["relations"].([]any) {
		m := r.(map[string]any)
		if m["role"] == "audio" && m["source"] == "replaced" {
			found = true
			if m["original_quality"] != true {
				t.Fatalf("换源后的源关联应标记为原声: %v", m)
			}
			if m["quality"] != "lossless" {
				t.Fatalf("换源后的源关联档位应为 lossless: %v", m)
			}
		}
	}
	if !found {
		t.Fatalf("没有找到 source=replaced 的音频关联: %v", view["relations"])
	}

	// 不应有任何转码任务（换源后不由这个功能负责转码，与自动转码设置无关）
	jobs, _, err := env.st.ListJobs(context.Background(), store.JobFilter{Page: 1, PageSize: 50, JobType: "transcode"})
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("换源不应排转码任务，实际 %d", len(jobs))
	}

	// 再换一次同名文件（同一个文件）应被拒绝
	rec = env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/source",
		map[string]string{"file_id": newSrc.ID}, tok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("同一文件换源应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 非 owner 不能换源
	_ = env.mkUser("u-rs-other", "rsother", "rsother@example.com", "user", "pass12345")
	otherTok := env.login("rsother", "pass12345")
	rec = env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/source",
		map[string]string{"file_id": oldSrc.ID}, otherTok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非 owner 换源应 403，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestReplaceSourceMv 验证 MV 换源：video 关联换成新视频，旧的网页版清晰度产物被清除，不排转码任务。
func TestReplaceSourceMv(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-rsm", "rsmuser", "rsm@example.com", "user", "pass12345")
	tok := env.login("rsmuser", "pass12345")

	mkVideo := func(id, sha string) store.File {
		codec := "h264"
		f, err := env.st.CreateFile(context.Background(), store.File{
			ID: id, SHA256: sha, SizeBytes: 2048, MimeType: "video/mp4", Kind: "video",
			StoragePath: "ab/" + id, Codec: &codec, UploadedBy: &owner.ID,
		})
		if err != nil {
			t.Fatalf("create file %s: %v", id, err)
		}
		return f
	}
	oldV := mkVideo("f-rsm-old", "sha-rsm-old")
	newV := mkVideo("f-rsm-new", "sha-rsm-new")
	webV := mkVideo("f-rsm-web", "sha-rsm-web")

	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-rsm", Kind: "mv", Title: "换源 MV", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: oldV.ID, Role: "video", IsPrimary: true, Source: "upload"},
		{FileID: webV.ID, Role: "video_web", Source: "transcoded"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	rec := env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/source",
		map[string]string{"file_id": newV.ID}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("MV 换源应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view := decodeJSONBody(t, rec.Body.Bytes())
	rels := view["relations"].([]any)
	hasWeb := false
	hasReplaced := false
	for _, r := range rels {
		m := r.(map[string]any)
		if m["role"] == "video_web" {
			hasWeb = true
		}
		if m["role"] == "video" && m["source"] == "replaced" {
			hasReplaced = true
		}
	}
	if !hasWeb {
		t.Fatalf("MV 换源后旧的网页版清晰度产物应保留: %v", rels)
	}
	if !hasReplaced {
		t.Fatalf("MV 换源后应有 source=replaced 的 video 关联: %v", rels)
	}
	jobs, _, _ := env.st.ListJobs(context.Background(), store.JobFilter{Page: 1, PageSize: 50, JobType: "transcode"})
	if len(jobs) != 0 {
		t.Fatalf("换源不应排转码任务，实际 %d", len(jobs))
	}
}
