package store

import (
	"context"
	"testing"
)

func TestPlaylistLifecycle(t *testing.T) {
	st := newEntriesStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "pl")

	// 造两个条目（一首歌 + 一个 MV），歌单里应能混放
	for _, e := range []struct{ id, kind, role string }{
		{"e-song", "song", "audio"},
		{"e-mv", "mv", "video"},
	} {
		rel := NewRelation{FileID: fid, Role: e.role, IsPrimary: true, Source: "upload"}
		if e.role == "audio" {
			rel.Quality = "hq"
		}
		if _, err := st.CreateEntry(ctx, Entry{
			ID: e.id, Kind: e.kind, Title: e.id, OwnerID: uid, Visibility: "private", Status: "ready",
		}, []NewRelation{rel}); err != nil {
			t.Fatalf("create entry %s: %v", e.id, err)
		}
	}

	pl, err := st.CreatePlaylist(ctx, Playlist{ID: "p1", OwnerID: uid, Name: "混合歌单", Kind: "normal"})
	if err != nil {
		t.Fatalf("create playlist: %v", err)
	}

	if _, err := st.AddPlaylistItem(ctx, pl.ID, "e-song", uid, nil); err != nil {
		t.Fatalf("add song: %v", err)
	}
	if _, err := st.AddPlaylistItem(ctx, pl.ID, "e-mv", uid, nil); err != nil {
		t.Fatalf("add mv: %v", err)
	}
	// 同一条目重复添加应冲突
	if _, err := st.AddPlaylistItem(ctx, pl.ID, "e-song", uid, nil); err != ErrConflict {
		t.Fatalf("重复添加应冲突，得到 %v", err)
	}

	items, err := st.PlaylistItems(ctx, pl.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("歌单条目数不符: %d err=%v", len(items), err)
	}
	if items[0].Position >= items[1].Position {
		t.Fatalf("追加顺序应按 position 递增: %+v", items)
	}

	// 调整顺序：把第一个移到后面
	if err := st.UpdatePlaylistItemPosition(ctx, pl.ID, items[0].ID, items[1].Position+5); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	items, _ = st.PlaylistItems(ctx, pl.ID)
	if items[0].EntryID != "e-mv" {
		t.Fatalf("重排后顺序不符: %+v", items)
	}

	// 详情里条目能批量取回
	entries, err := st.EntriesByIDs(ctx, []string{"e-song", "e-mv"})
	if err != nil || len(entries) != 2 {
		t.Fatalf("批量取条目失败: %d err=%v", len(entries), err)
	}
	if entries["e-mv"].Kind != "mv" {
		t.Fatalf("条目类型不符: %+v", entries["e-mv"].Kind)
	}

	// 移除条目 + 删除歌单
	if err := st.RemovePlaylistItem(ctx, pl.ID, items[0].ID); err != nil {
		t.Fatalf("remove item: %v", err)
	}
	if list, total, err := st.ListPlaylists(ctx, uid, 1, 10); err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("list: total=%d len=%d err=%v", total, len(list), err)
	}
	if err := st.DeletePlaylist(ctx, pl.ID); err != nil {
		t.Fatalf("delete playlist: %v", err)
	}
	if _, err := st.GetPlaylist(ctx, pl.ID); err != ErrNotFound {
		t.Fatalf("删除后应查不到，得到 %v", err)
	}
}
