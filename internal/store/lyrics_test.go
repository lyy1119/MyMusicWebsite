package store

import (
	"context"
	"testing"
)

func TestLyricsLibraryAndLinking(t *testing.T) {
	st := newEntriesStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "ly")

	// 歌词文件
	lf, err := st.CreateFile(ctx, File{
		ID: "lyric-file", SHA256: "lyric-sha", SizeBytes: 64, MimeType: "text/plain; charset=utf-8",
		Kind: "lyrics", StoragePath: "aa/lyric.lrc", UploadedBy: &uid,
	})
	if err != nil {
		t.Fatalf("create lyric file: %v", err)
	}

	lyric, err := st.CreateLyric(ctx, Lyric{
		ID: "ly-1", OwnerID: uid, FileID: lf.ID, Name: "测试歌词", Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create lyric: %v", err)
	}

	// 同一文件重复登记：返回既有记录而不是报错（去重）
	again, err := st.CreateLyric(ctx, Lyric{
		ID: "ly-2", OwnerID: uid, FileID: lf.ID, Name: "重复", Visibility: "public",
	})
	if err != nil {
		t.Fatalf("重复登记应复用: %v", err)
	}
	if again.ID != lyric.ID {
		t.Fatalf("重复登记应复用同一记录，得到 %s vs %s", again.ID, lyric.ID)
	}

	// 修改可见性
	vis := "public"
	if _, err := st.UpdateLyric(ctx, lyric.ID, nil, &vis, nil); err != nil {
		t.Fatalf("update lyric: %v", err)
	}

	// 建歌与 MV，挂歌词、互相关联
	for _, e := range []struct{ id, kind, role string }{
		{"song-1", "song", "audio"},
		{"mv-1", "mv", "video"},
	} {
		rel := NewRelation{FileID: fid, Role: e.role, IsPrimary: true, Source: "upload"}
		if e.role == "audio" {
			rel.Quality = "hq"
		}
		if _, err := st.CreateEntry(ctx, Entry{
			ID: e.id, Kind: e.kind, Title: e.id, OwnerID: uid, Visibility: "private", Status: "ready",
		}, []NewRelation{rel}); err != nil {
			t.Fatalf("create %s: %v", e.id, err)
		}
	}
	if err := st.AddRelation(ctx, "song-1", NewRelation{FileID: lf.ID, Role: "lyrics", Source: "upload"}); err != nil {
		t.Fatalf("attach lyric: %v", err)
	}

	got, err := st.LyricOfEntry(ctx, "song-1")
	if err != nil || got == nil || got.ID != lyric.ID {
		t.Fatalf("条目歌词查询失败: %+v err=%v", got, err)
	}

	if err := st.LinkEntries(ctx, "song-1", "mv-1"); err != nil {
		t.Fatalf("link: %v", err)
	}
	song, _ := st.GetEntry(ctx, "song-1")
	mv, _ := st.GetEntry(ctx, "mv-1")
	if song.LinkedMVEntryID == nil || *song.LinkedMVEntryID != "mv-1" {
		t.Fatalf("歌曲未关联 MV: %+v", song.LinkedMVEntryID)
	}
	if mv.LinkedAudioEntryID == nil || *mv.LinkedAudioEntryID != "song-1" {
		t.Fatalf("MV 未关联歌曲: %+v", mv.LinkedAudioEntryID)
	}

	// 解除关联
	if err := st.DeleteEntryLink(ctx, "song-1", "mv-1"); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	song, _ = st.GetEntry(ctx, "song-1")
	mv, _ = st.GetEntry(ctx, "mv-1")
	if song.LinkedMVEntryID != nil || mv.LinkedAudioEntryID != nil {
		t.Fatal("解除后关联应为空")
	}
}
