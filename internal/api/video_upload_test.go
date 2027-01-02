package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVideoUploadModes(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	env := newTestEnv(t)
	env.mkUser("u-video", "videouser", "video@example.com", "user", "pass12345")
	token := env.login("videouser", "pass12345")
	f := env.mkFile("source.mp4", "sha-video", "video", "video/mp4")
	path, err := env.srv.absMediaPath(f.StoragePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	const endpoint = "/api/media/entries"
	audio := map[string]any{"file_id": f.ID, "audio_only": true}
	if rec := env.do(http.MethodPost, endpoint, audio, token); rec.Code != 422 {
		t.Fatalf("missing source: %d %s", rec.Code, rec.Body.String())
	}
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=s=64x64", "-f", "lavfi", "-i", "sine", "-t", "1", "-c:v", "mpeg4", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, tc := range []struct {
		name      string
		body      map[string]any
		kind      string
		extraSong bool
		refs      int64
	}{
		{"audio", audio, "song", false, 0},
		{"video", map[string]any{"file_id": f.ID, "extract_audio": false}, "mv", false, 1},
		{"default", map[string]any{"file_id": f.ID}, "mv", true, 2},
	} {
		rec := env.do(http.MethodPost, endpoint, tc.body, token)
		if rec.Code != 201 {
			t.Fatalf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
		result := decodeJSONBody(t, rec.Body.Bytes())
		if result["kind"] != tc.kind || (result["audio_entry"] != nil) != tc.extraSong {
			t.Fatalf("%s: %v", tc.name, result)
		}
		src, err := env.st.GetFile(t.Context(), f.ID)
		if err != nil || src.RefCount != tc.refs {
			t.Fatalf("%s: refs=%d err=%v", tc.name, src.RefCount, err)
		}
	}
}
