package api

import (
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestOriginalQualityVirtual 验证：原声（original）是虚拟档位 ——
// 有源音频文件的条目就有 original 选项；选 original 取源文件；
// 同档位同时有源文件与转码产物时选档位取转码产物；下载列表里有原声一项。
func TestOriginalQualityVirtual(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-orig", "origuser", "orig@example.com", "user", "pass12345")
	tok := env.login("origuser", "pass12345")

	src := env.mkFile("f-osrc", "sha-osrc", "audio", "audio/flac")
	hq := env.mkFile("f-ohq", "sha-ohq", "audio", "audio/mp4")
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-orig", Kind: "song", Title: "原声测试", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: src.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
		{FileID: hq.ID, Role: "audio", Quality: "hq", Source: "transcoded"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	// 源文件 300 字节、转码产物 100 字节，用来区分取的是哪条
	if err := writeMediaFile(env, "ab/"+src.ID, 300); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := writeMediaFile(env, "ab/"+hq.ID, 100); err != nil {
		t.Fatalf("write hq: %v", err)
	}

	view := decodeJSONBody(t, env.do(http.MethodGet, "/api/media/entries/"+entry.ID, nil, tok).Body.Bytes())
	qualities := view["qualities"].([]any)
	hasOriginal := false
	for _, q := range qualities {
		if q == "original" {
			hasOriginal = true
		}
	}
	if !hasOriginal {
		t.Fatalf("qualities 应包含 original：%v", qualities)
	}

	// 下载列表里有原声一项
	options := view["download_options"].([]any)
	hasOriginalOption := false
	for _, raw := range options {
		opt := raw.(map[string]any)
		if opt["quality"] == "original" && opt["kind"] == "audio" {
			hasOriginalOption = true
		}
	}
	if !hasOriginalOption {
		t.Fatalf("download_options 应包含原声：%v", options)
	}

	// quality=original 取源文件（300 字节）
	rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?kind=audio&quality=original", nil, tok)
	if rec.Code != http.StatusOK || rec.Body.Len() != 300 {
		t.Fatalf("原声应取源文件（300 字节），实际 %d / %d 字节", rec.Code, rec.Body.Len())
	}
	// quality=hq 同档位优先取转码产物（100 字节）
	rec = env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?kind=audio&quality=hq", nil, tok)
	if rec.Code != http.StatusOK || rec.Body.Len() != 100 {
		t.Fatalf("hq 档位应优先取转码产物（100 字节），实际 %d / %d 字节", rec.Code, rec.Body.Len())
	}

	// 没有源音频文件的条目不会出现 original
	noSrc, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-nosrc", Kind: "song", Title: "无源", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: hq.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "transcoded"},
	})
	if err != nil {
		t.Fatalf("create entry2: %v", err)
	}
	view2 := decodeJSONBody(t, env.do(http.MethodGet, "/api/media/entries/"+noSrc.ID, nil, tok).Body.Bytes())
	for _, q := range view2["qualities"].([]any) {
		if q == "original" {
			t.Fatalf("没有源音频文件时不应出现 original：%v", view2["qualities"])
		}
	}
}

// TestIsFlacSource 验证 FLAC 源判定（决定转码产物用 Ogg 容器）。
func TestIsFlacSource(t *testing.T) {
	codec := "flac"
	if !isFlacSource(store.File{Codec: &codec, MimeType: "audio/flac", StoragePath: "ab/x"}) {
		t.Fatal("flac 编码应判定为 FLAC 源")
	}
	if !isFlacSource(store.File{MimeType: "audio/x-flac", StoragePath: "ab/x"}) {
		t.Fatal("flac MIME 应判定为 FLAC 源")
	}
	if !isFlacSource(store.File{StoragePath: "ab/x.flac"}) {
		t.Fatal(".flac 扩展名应判定为 FLAC 源")
	}
	aac := "aac"
	if isFlacSource(store.File{Codec: &aac, MimeType: "audio/mp4", StoragePath: "ab/x.m4a"}) {
		t.Fatal("AAC 源不应判定为 FLAC 源")
	}
}
