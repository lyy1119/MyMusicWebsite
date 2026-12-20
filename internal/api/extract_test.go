package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestExtractMetaFromSource 验证「提取 meta」：从源文件名/标签重新得到标题与歌手并更新条目。
func TestExtractMetaFromSource(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-ex", "exuser", "ex@example.com", "user", "pass12345")
	tok := env.login("exuser", "pass12345")

	name := "New Artist - New Title.mp3"
	f, err := env.st.CreateFile(context.Background(), store.File{
		ID: "f-ex", SHA256: "sha-ex", SizeBytes: 1024, MimeType: "audio/mpeg", Kind: "audio",
		StoragePath: "ab/f-ex", OriginalName: &name, UploadedBy: &owner.ID,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	if err := writeMediaFile(env, "ab/f-ex", 1024); err != nil {
		t.Fatalf("write media: %v", err)
	}
	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-ex", Kind: "song", Title: "旧标题", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: f.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	rec := env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/meta/extract", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("提取 meta 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view := decodeJSONBody(t, rec.Body.Bytes())
	if view["title"] != "New Title" || view["artist"] != "New Artist" {
		t.Fatalf("应从文件名提取 meta，实际 title=%v artist=%v", view["title"], view["artist"])
	}

	// 无权用户（非 owner）不能提取
	_ = env.mkUser("u-ex-other", "exother", "exother@example.com", "user", "pass12345")
	otherTok := env.login("exother", "pass12345")
	rec = env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/meta/extract", nil, otherTok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非 owner 应 403，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestExtractCoverNoEmbedded 验证源音频没有内嵌封面时返回 422（不会误删现有封面）。
func TestExtractCoverNoEmbedded(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-ec", "ecuser", "ec@example.com", "user", "pass12345")
	tok := env.login("ecuser", "pass12345")

	f, err := env.st.CreateFile(context.Background(), store.File{
		ID: "f-ec", SHA256: "sha-ec", SizeBytes: 1024, MimeType: "audio/mpeg", Kind: "audio",
		StoragePath: "ab/f-ec", UploadedBy: &owner.ID,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	if err := writeMediaFile(env, "ab/f-ec", 1024); err != nil {
		t.Fatalf("write media: %v", err)
	}
	entry, err := env.st.CreateEntry(context.Background(), store.Entry{
		ID: "e-ec", Kind: "song", Title: "无内嵌封面", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{
		{FileID: f.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	rec := env.do(http.MethodPost, "/api/media/entries/"+entry.ID+"/cover/extract", nil, tok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("没有内嵌封面应 422，实际 %d %s", rec.Code, rec.Body.String())
	}
}
