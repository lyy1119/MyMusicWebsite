package api

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// makePNG 生成一张纯色 PNG，用于封面相关测试。
func makePNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 160, B: 130, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 PNG: %v", err)
	}
	return buf.Bytes()
}

// pngBounds 解析响应体，返回宽高。
func pngBounds(t *testing.T, body []byte) (int, int) {
	t.Helper()
	cfg, err := png.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("解码 PNG: %v", err)
	}
	return cfg.Width, cfg.Height
}

// TestEntryCoverThreeSizes 验证 512 / 128 / 64 三档封面都能按尺寸返回。
func TestEntryCoverThreeSizes(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-cs", "csowner", "cs@example.com", "user", "pass12345")

	// 上传一张 800x800 的图片作为封面源文件
	raw := makePNG(t, 800)
	coverFile := env.mkFile("file-cs", "sha-cs", "image", "image/png")
	abs := filepath.Join(env.srv.cfg.MediaRoot, coverFile.StoragePath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, raw, 0o644); err != nil {
		t.Fatalf("写封面文件: %v", err)
	}

	entry := env.mkEntry("e-cs", owner.ID, "封面三档", "global")

	// 走真实的封面替换逻辑：生成三档并挂上关系
	tok := env.login("csowner", "pass12345")
	rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"cover_file_id": coverFile.ID}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置封面应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	want := map[string]int{"large": 512, "medium": 128, "small": 64}
	for size, px := range want {
		rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/cover?size="+size, nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 封面应 200，实际 %d", size, rec.Code)
		}
		w, h := pngBounds(t, rec.Body.Bytes())
		if w != px || h != px {
			t.Fatalf("%s 封面尺寸应为 %dx%d，实际 %dx%d", size, px, px, w, h)
		}
	}
}

// TestCoverMediumGeneratedOnDemand 验证老条目（只有 512/64）请求 128 时会即时补生成。
func TestCoverMediumGeneratedOnDemand(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-cm", "cmowner", "cm@example.com", "user", "pass12345")

	large := makePNG(t, 512)
	file := env.mkFile("file-cm", "sha-cm", "image", "image/png")
	abs := filepath.Join(env.srv.cfg.MediaRoot, file.StoragePath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, large, 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}

	// 只挂 cover_large，模拟历史数据
	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-cm", Kind: "song", Title: "老条目", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{{FileID: file.ID, Role: "cover_large", Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/cover?size=medium", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("按需生成 128 封面应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	w, h := pngBounds(t, rec.Body.Bytes())
	if w != 128 || h != 128 {
		t.Fatalf("应返回 128x128，实际 %dx%d", w, h)
	}

	// 生成的关系应已落库，再请求不会重复生成
	again, err := env.st.GetEntry(context.Background(), entry.ID)
	if err != nil {
		t.Fatalf("get entry: %v", err)
	}
	hasMedium := false
	for _, rel := range again.Relations {
		if rel.Role == "cover_medium" {
			hasMedium = true
		}
	}
	if !hasMedium {
		t.Fatal("按需生成的 cover_medium 关系应已入库")
	}
}

// TestCoverDownloadDisposition 验证 ?download=1 时封面作为附件下载（文件名带曲名）。
func TestCoverDownloadDisposition(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-cd", "cdowner", "cd@example.com", "user", "pass12345")

	raw := makePNG(t, 800)
	coverFile := env.mkFile("file-cd", "sha-cd", "image", "image/png")
	abs := filepath.Join(env.srv.cfg.MediaRoot, coverFile.StoragePath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, raw, 0o644); err != nil {
		t.Fatalf("写封面文件: %v", err)
	}
	entry := env.mkEntry("e-cd", owner.ID, "封面下载测试", "global")
	tok := env.login("cdowner", "pass12345")
	if rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"cover_file_id": coverFile.ID}, tok); rec.Code != http.StatusOK {
		t.Fatalf("设置封面失败: %d", rec.Code)
	}

	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/cover?size=large&download=1", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("下载封面应 200，实际 %d", rec.Code)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, "filename*=UTF-8''") {
		t.Fatalf("应返回附件头，实际 %q", cd)
	}

	// 不带 download 仍按内联返回
	rec = env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/cover?size=large", nil, tok)
	if got := rec.Header().Get("Content-Disposition"); got != "" {
		t.Fatalf("普通封面请求不应带 Content-Disposition，实际 %q", got)
	}
}

func TestInvalidCoverKeepsOldSet(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("keep", "keeper", "keep@example.com", "user", "pass12345")
	tok := env.login("keeper", "pass12345")
	good := env.mkFile("good", "sha-good", "image", "image/png")
	bad := env.mkFile("broken", "sha-broken", "image", "image/png")
	if err := writeMediaFile(env, bad.StoragePath, 64); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.srv.cfg.MediaRoot, good.StoragePath), makePNG(t, 600), 0644); err != nil {
		t.Fatal(err)
	}
	e := env.mkEntry("keep-entry", owner.ID, "keep", "global")
	for _, id := range []string{good.ID, bad.ID} {
		rec := env.do(http.MethodPatch, "/api/media/entries/"+e.ID, map[string]any{"cover_file_id": id}, tok)
		if (id == good.ID && rec.Code != 200) || (id == bad.ID && rec.Code != 422) {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	e, err := env.st.GetEntry(t.Context(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"cover_large", "cover_medium", "cover_small"} {
		if !hasCoverRole(e, role) {
			t.Errorf("lost %s", role)
		}
	}
}

// 与真实音频转码测试共用 MMW_TEST_FFMPEG 开关。
func TestRegenerateMVCover(t *testing.T) {
	if os.Getenv("MMW_TEST_FFMPEG") != "1" {
		t.Skip("set MMW_TEST_FFMPEG=1 for real video frames")
	}
	env := newTestEnv(t)
	owner := env.mkUser("mv", "mvowner", "mv@example.com", "user", "pass12345")
	tok := env.login("mvowner", "pass12345")
	video := env.mkFile("clip.mp4", "sha-clip", "video", "video/mp4")
	path := filepath.Join(env.srv.cfg.MediaRoot, video.StoragePath)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=320x240:d=1", "-c:v", "mpeg4", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	e, err := env.st.CreateEntry(t.Context(), store.Entry{ID: "mv-test", Kind: "mv", Title: "test", OwnerID: owner.ID, Visibility: "global", Status: "ready"},
		[]store.NewRelation{{FileID: video.ID, Role: "video", Source: "upload", IsPrimary: true}})
	if err != nil {
		t.Fatal(err)
	}
	old, err := env.srv.coverRelationsFromRaw(t.Context(), owner.ID, makePNG(t, 600), "upload")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.st.ReplaceCoverRelations(t.Context(), e.ID, old); err != nil {
		t.Fatal(err)
	}
	url := "/api/media/entries/" + e.ID + "/cover"
	etag := env.do("GET", url+"?size=medium", nil, "").Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	for _, action := range []string{"regenerate", "regenerate", "extract"} {
		rec := env.do("POST", url+"/"+action, nil, tok)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", action, rec.Code, rec.Body.String())
		}
		updated, err := env.st.GetEntry(t.Context(), e.ID)
		if err != nil || len(updated.Relations) != 4 {
			t.Fatalf("expected video and three covers: %v %+v", err, updated.Relations)
		}
		for size, px := range map[string]int{"large": 512, "medium": 128, "small": 64} {
			rec = env.do("GET", url+"?size="+size, nil, "")
			w, h := pngBounds(t, rec.Body.Bytes())
			if w != px || h != px {
				t.Fatalf("%s: %dx%d", size, w, h)
			}
		}
		req := httptest.NewRequest("GET", url+"?size=medium", nil)
		req.Header.Set("If-None-Match", etag)
		rec = httptest.NewRecorder()
		env.handler.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Header().Get("ETag") == etag {
			t.Fatal("old medium still cached")
		}
	}
	for _, r := range old {
		f, err := env.st.GetFile(t.Context(), r.FileID)
		if err != nil || f.RefCount != 0 {
			t.Fatalf("stale %s: refs=%d %v", r.Role, f.RefCount, err)
		}
	}
}
