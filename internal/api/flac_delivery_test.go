package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 单独运行，避免其他用例缓存模拟的 FFmpeg 路径。需要FFmpeg 与 ffprobe。
func TestFLACDelivery(t *testing.T) {
	if os.Getenv("MMW_TEST_FFMPEG") != "1" {
		t.Skip("set MMW_TEST_FFMPEG=1 for real transcoding")
	}
	env := newTestEnv(t)
	owner := env.mkUser("u-flac", "flacuser", "flac@example.com", "user", "pass12345")
	rate := int64(2400)
	f, err := env.st.CreateFile(t.Context(), store.File{ID: "sample.flac", SHA256: "sha-flac", Kind: "audio", MimeType: "audio/flac", StoragePath: "ab/sample.flac", SizeBytes: 1024, BitrateKbps: &rate})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(env.srv.cfg.MediaRoot, f.StoragePath)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "anoisesrc=sample_rate=96000:duration=1:seed=42", "-ac", "2", "-c:a", "flac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	e, err := env.st.CreateEntry(t.Context(), store.Entry{ID: "flac", Kind: "song", Title: "FLAC", OwnerID: owner.ID, Visibility: "global", Status: "ready", Downloadable: true}, []store.NewRelation{{FileID: f.ID, Role: "audio", Source: "upload", IsPrimary: true, Quality: "hires"}})
	if err != nil {
		t.Fatal(err)
	}
	// 每轮只领取一条，确保封装在领取下一个任务前已提交。重复重转前删除清单，
	// 防止旧映射或相同哈希产物让测试误通过。
	env.mkUser("manager-flac", "adminflac", "adminflac@example.com", "admin", "pass12345")
	for _, mode := range []string{"auto", "owner", "admin"} {
		switch mode {
		case "auto":
			env.srv.enqueueAudioLadder(t.Context(), e.ID, f.ID, "hires", false)
		case "owner":
			rec := env.do("POST", "/api/media/entries/flac/transcode", nil, env.login("flacuser", "pass12345"))
			if rec.Code != 202 {
				t.Fatal(rec.Code, rec.Body.String())
			}
		case "admin":
			rec := env.do("POST", "/api/admin/maintenance/transcode?force=1", map[string]any{"ids": []string{e.ID, e.ID}}, env.login("adminflac", "pass12345"))
			if rec.Code != 202 {
				t.Fatal(rec.Code, rec.Body.String())
			}
		}
		checkInlinePackaging(t, env, e.ID, mode)
	}
	e, err = env.st.GetEntry(t.Context(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	for q, codec := range map[string]string{"hires": "flac", "lossless": "flac", "hq": "aac", "standard": "aac", "fluent": "aac"} {
		r := exactAudioRelation(e, q)
		if r == nil || r.Source != "transcoded" || derefStr(r.File.Codec) != codec {
			t.Errorf("%s: expected %s, got %+v", q, codec, r)
			continue
		}
		t.Logf("%s: %s %s %d bytes", q, r.File.MimeType, codec, r.File.SizeBytes)
		if r.StreamID == "" {
			t.Fatalf("%s 未关联 HLS", q)
		}
		prefix := "/api/media/entries/flac/hls/audio/" + q + "/" + r.StreamID + "/"
		index := env.do("GET", prefix+"index.m3u8", nil, "")
		for _, tag := range []string{"#EXT-X-MAP:", "#EXT-X-BYTERANGE:", "media.m4s", "#EXT-X-ENDLIST"} {
			if index.Code != 200 || !bytes.Contains(index.Body.Bytes(), []byte(tag)) || bytes.Contains(index.Body.Bytes(), []byte("access_token")) {
				t.Fatalf("%s 清单异常 %s", q, index.Body.String())
			}
		}
		req := httptest.NewRequest("GET", prefix+"media.m4s", nil)
		req.Header.Set("Range", "bytes=0-31")
		part := httptest.NewRecorder()
		env.handler.ServeHTTP(part, req)
		if part.Code != 206 || part.Body.Len() != 32 || !bytes.Contains(part.Body.Bytes(), []byte("ftyp")) {
			t.Fatalf("%s 分片异常 %d", q, part.Code)
		}
		if q == "hq" {
			path, _, err := env.st.StreamPaths(t.Context(), r.File.ID, r.StreamID)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(env.srv.cfg.MediaRoot, path)); err != nil {
				t.Fatal(err)
			}
			if err := env.srv.packageStream(t.Context(), transcodePayload{EntryID: e.ID, FileID: r.File.ID}); err != nil {
				t.Fatal(err)
			}
			if rec := env.do("GET", prefix+"index.m3u8", nil, ""); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), index.Body.Bytes()) {
				t.Fatal("重建未恢复缺失的清单")
			}
		}
		for _, action := range []string{"stream", "download"} {
			rec := env.do(http.MethodGet, "/api/media/entries/flac/"+action+"?kind=audio&quality="+q, nil, "")
			if rec.Code != 200 || rec.Header().Get("Content-Type") != r.File.MimeType || int64(rec.Body.Len()) != r.File.SizeBytes {
				t.Errorf("%s %s: expected playback copy, got %d / %d bytes", action, q, rec.Code, rec.Body.Len())
			}
		}
	}
	rec := env.do(http.MethodGet, "/api/media/entries/flac/download?kind=audio&quality=original", nil, "")
	if rec.Code != 200 || !bytes.HasPrefix(rec.Body.Bytes(), []byte("fLaC")) {
		t.Fatal("missing original FLAC")
	}
}

func checkInlinePackaging(t *testing.T, env *testEnv, id, mode string) {
	t.Helper()
	ctx := t.Context()
	for i := 0; i < 5; i++ {
		job, err := env.st.ClaimJob(ctx, []string{"transcode"})
		if err != nil {
			t.Fatal(mode, i, err)
		}
		var payload transcodePayload
		raw, err := env.st.JobPayload(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatal(err)
		}
		target := transcodeTargets[payload.Variant]
		if target.quality == "" || payload.Force != (mode != "auto") {
			t.Fatal(mode, payload)
		}
		if mode != "auto" {
			e, err := env.st.GetEntry(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			r := exactAudioRelation(e, target.quality)
			index, _, err := env.st.StreamPaths(ctx, r.File.ID, r.StreamID)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(env.srv.cfg.MediaRoot, index)); err != nil {
				t.Fatal(err)
			}
		}
		env.srv.processTranscodeJob(ctx, job)
		e, err := env.st.GetEntry(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		r := exactAudioRelation(e, target.quality)
		if r == nil || r.StreamID == "" {
			t.Fatalf("%s: %s 完成时缺少封装", mode, payload.Variant)
		}
		rec := env.do("GET", "/api/media/entries/"+id+"/hls/audio/"+target.quality+"/"+r.StreamID+"/index.m3u8", nil, "")
		if rec.Code != 200 {
			t.Fatalf("%s: %s 清单不可读 %d", mode, payload.Variant, rec.Code)
		}
	}
	if _, err := env.st.ClaimJob(ctx, []string{"transcode"}); err != store.ErrNotFound {
		t.Fatalf("%s: 存在额外任务或队列错误 %v", mode, err)
	}
}
