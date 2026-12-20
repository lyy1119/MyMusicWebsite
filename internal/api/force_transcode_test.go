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

// 用假的 ffmpeg/ffprobe 验证：管理员「强制重转」后，歌曲确实会生成下级音质关联。
// （真 ffmpeg 不在测试环境里，这里替换成只做文件拷贝与学生报告的脚本）
func TestForceTranscodeCreatesAudioRelations(t *testing.T) {
	dir := t.TempDir()
	ffmpeg := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte(`#!/bin/sh
src=""; prev=""; last=""
for a in "$@"; do
  if [ "$prev" = "-i" ]; then src="$a"; fi
  prev="$a"; last="$a"
done
cp "$src" "$last"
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
	// media 包会在进程内缓存第一次探测到的路径；全量测试里可能已经被别处缓存成空路径
	if !media.FFmpegAvailable() {
		t.Skip("ffmpeg 路径已在本进程被缓存，跳过（单独 -run 该测试时可执行）")
	}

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

	rec := env.do(http.MethodPost, "/api/admin/maintenance/transcode?force=1", nil, tok)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("force transcode: %d %s", rec.Code, rec.Body.String())
	}
	env.srv.DrainTranscode(context.Background())

	view := decodeJSONBody(t, env.do(http.MethodGet, "/api/media/entries/"+entry.ID, nil, tok).Body.Bytes())
	qualities := view["qualities"].([]any)
	got := map[string]bool{}
	for _, q := range qualities {
		got[q.(string)] = true
	}
	for _, want := range []string{"standard", "fluent", "hq", "original"} {
		if !got[want] {
			t.Fatalf("强制重转后应包含音质 %q，实际 qualities=%v", want, qualities)
		}
	}
}
