package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 用假的 ffmpeg/ffprobe 验证：管理员「强制重转」后，歌曲确实会生成下级音质关联。
// （真 ffmpeg 不在测试环境里，这里替换成只做文件拷贝与模拟探测的脚本）
func TestForceTranscodeCreatesAudioRelations(t *testing.T) {
	// 在独立进程运行，避免其他测试已缓存系统 FFmpeg 路径，或保留已删除的临时路径。
	if os.Getenv("MMW_FORCE_TEST_CHILD") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestForceTranscodeCreatesAudioRelations$")
		cmd.Env = append(os.Environ(), "MMW_FORCE_TEST_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	dir := t.TempDir()
	ffmpeg := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte(`#!/bin/sh
src=""; prev=""; last=""
for a in "$@"; do
  if [ "$prev" = "-i" ]; then src="$a"; fi
  prev="$a"; last="$a"
done
if [ "$last" = "index.m3u8" ]; then exit 1; fi
cp "$src" "$last" && printf "encoded" >> "$last"
`), 0o755); err != nil {
		t.Fatalf("write fake ffmpeg: %v", err)
	}
	ffprobe := filepath.Join(dir, "ffprobe")
	if err := os.WriteFile(ffprobe, []byte(`#!/bin/sh
cat <<'JSON'
{"format":{"duration":"180.0","bit_rate":"320000"},"streams":[{"codec_type":"audio","codec_name":"mp3","bit_rate":"320000","sample_rate":"44100","channels":2}]}
JSON
`), 0o755); err != nil {
		t.Fatalf("write fake ffprobe: %v", err)
	}
	t.Setenv("FFMPEG_PATH", ffmpeg)
	t.Setenv("FFPROBE_PATH", ffprobe)
	env := newTestEnv(t)
	owner := env.mkUser("u-force", "forceuser", "force@example.com", "user", "pass12345")
	_ = env.mkUser("u-force-admin", "forceadmin", "forceadmin@example.com", "admin", "pass12345")
	tok := env.login("forceadmin", "pass12345")

	bitrate := int64(320)
	codec := "mp3"
	src, err := env.st.CreateFile(context.Background(), store.File{
		ID: "f-ferc", SHA256: "sha-ferc", SizeBytes: 2048, MimeType: "audio/mpeg", Kind: "audio",
		StoragePath: "ab/f-ferc", BitrateKbps: &bitrate, Codec: &codec,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	if err := writeMediaFile(env, "ab/"+src.ID, 2048); err != nil {
		t.Fatalf("write media: %v", err)
	}
	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-ferc", Kind: "song", Title: "强制重转测试", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: src.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	rec := env.do(http.MethodPost, "/api/admin/maintenance/transcode?force=1", map[string]any{"ids": []string{entry.ID}}, tok)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("force transcode: %d %s", rec.Code, rec.Body.String())
	}
	env.srv.DrainTranscode(context.Background())

	// 模拟 M3U8 构建失败，三档都应报告错误，且仍可独立使用 Range。
	jobs, total, err := env.st.ListJobs(t.Context(), store.JobFilter{JobType: "transcode", Page: 1, PageSize: 10})
	if err != nil || total != 3 {
		t.Fatal(total, err)
	}
	for _, job := range jobs {
		if job.Status != "failed" || !strings.Contains(derefStr(job.LastError), "M3U8") {
			t.Fatalf("封装失败未反映在原任务中：%+v", job)
		}
	}
	for _, q := range []string{"hq", "standard", "fluent"} {
		req := httptest.NewRequest("GET", "/api/media/entries/"+entry.ID+"/stream?quality="+q, nil)
		req.Header.Set("Range", "bytes=0-7")
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, req)
		if rec.Code != 206 || rec.Body.Len() != 8 || rec.Header().Get("X-Quality-Used") != q {
			t.Fatalf("%s Range 回退失败 %d", q, rec.Code)
		}
	}
	view := decodeJSONBody(t, env.do(http.MethodGet, "/api/media/entries/"+entry.ID, nil, tok).Body.Bytes())
	qualities := view["qualities"].([]any)
	got := map[string]bool{}
	for _, q := range qualities {
		got[q.(string)] = true
	}
	for _, want := range []string{"standard", "fluent", "hq"} {
		if !got[want] {
			t.Fatalf("强制重转后应包含音质 %q，实际 qualities=%v", want, qualities)
		}
	}
}
