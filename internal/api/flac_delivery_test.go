package api

import (
	"bytes"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 单独运行，避免其他用例缓存模拟的 FFmpeg 路径。需要带 libvorbis 的 FFmpeg 与 ffprobe。
func TestFLACDelivery(t *testing.T) {
	if os.Getenv("MMW_TEST_FFMPEG") != "1" {
		t.Skip("set MMW_TEST_FFMPEG=1 for real transcoding")
	}
	env := newTestEnv(t)
	owner := env.mkUser("u-flac", "flacuser", "flac@example.com", "user", "pass12345")
	f := env.mkFile("sample.flac", "sha-flac", "audio", "audio/flac")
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
	env.srv.enqueueAudioLadder(t.Context(), e.ID, f.ID, "hires", false, true)
	env.srv.DrainTranscode(t.Context())
	e, err = env.st.GetEntry(t.Context(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	for q, codec := range map[string]string{"hires": "flac", "lossless": "flac", "hq": "vorbis", "standard": "vorbis", "fluent": "vorbis"} {
		r := exactAudioRelation(e, q)
		if r == nil || r.Source != "transcoded" || derefStr(r.File.Codec) != codec {
			t.Errorf("%s: expected Ogg %s, got %+v", q, codec, r)
			continue
		}
		t.Logf("%s: %s %s %d bytes", q, r.File.MimeType, codec, r.File.SizeBytes)
		for _, action := range []string{"stream", "download"} {
			rec := env.do(http.MethodGet, "/api/media/entries/flac/"+action+"?kind=audio&quality="+q, nil, "")
			if rec.Code != 200 || !bytes.HasPrefix(rec.Body.Bytes(), []byte("OggS")) || int64(rec.Body.Len()) != r.File.SizeBytes {
				t.Errorf("%s %s: expected Ogg, got %d / %d bytes", action, q, rec.Code, rec.Body.Len())
			}
		}
	}
	rec := env.do(http.MethodGet, "/api/media/entries/flac/download?kind=audio&quality=original", nil, "")
	if rec.Code != 200 || !bytes.HasPrefix(rec.Body.Bytes(), []byte("fLaC")) {
		t.Fatal("missing original FLAC")
	}
}
