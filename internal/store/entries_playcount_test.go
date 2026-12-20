package store

import (
	"context"
	"testing"
)

// TestGlobalPlayCountAndArtistSort 验证：条目播放次数 = 全站（所有用户）之和；
// 支持按歌手/专辑排序，同歌手/同专辑内部按标题字典序。
func TestGlobalPlayCountAndArtistSort(t *testing.T) {
	st := newEntriesStore(t)
	ctx := context.Background()
	u1, f1 := mkUserAndFile(t, st, "pc1")
	u2, f2 := mkUserAndFile(t, st, "pc2")
	_, f3 := mkUserAndFile(t, st, "pc3")

	mk := func(id, title, artist, album, fileID string) {
		artistCopy := artist
		albumCopy := album
		if _, err := st.CreateEntry(ctx, Entry{
			ID: id, Kind: "song", Title: title, Artist: &artistCopy, Album: &albumCopy,
			OwnerID: u1, Visibility: "global", Status: "ready",
		}, []NewRelation{{FileID: fileID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}}); err != nil {
			t.Fatalf("create entry %s: %v", id, err)
		}
	}
	mk("e-b", "beta", "Beta", "Zed", f1)
	mk("e-a1", "alpha", "Alpha", "Same", f2)
	mk("e-a2", "Beta Song", "Alpha", "Same", f3)

	// 全站播放次数：两个用户各播一次 e-a1，再播一次更长的 e-a1
	if err := st.UpsertHistory(ctx, u1, "e-a1", 1000, 3000, "direct", ""); err != nil {
		t.Fatalf("history u1: %v", err)
	}
	if err := st.UpsertHistory(ctx, u2, "e-a1", 1000, 3000, "direct", ""); err != nil {
		t.Fatalf("history u2: %v", err)
	}
	if err := st.UpsertHistory(ctx, u1, "e-a1", 2500, 3000, "direct", ""); err != nil {
		t.Fatalf("history u1#2: %v", err)
	}

	list, _, err := st.ListEntries(ctx, EntryFilter{Sort: "-play_count", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) == 0 || list[0].ID != "e-a1" {
		t.Fatalf("按播放次数排序，e-a1 应排第一: %+v", list[0].ID)
	}
	if list[0].PlayCount != 2 {
		t.Fatalf("e-a1 的全站播放次数应为 2（两个用户各一次），实际 %d", list[0].PlayCount)
	}

	// 按歌手排序：Alpha 在前，同为 Alpha 的两个条目按标题字典序 alpha / Beta Song
	byArtist, _, err := st.ListEntries(ctx, EntryFilter{Sort: "artist", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list artist: %v", err)
	}
	got := make([]string, 0, len(byArtist))
	for _, e := range byArtist {
		got = append(got, e.ID)
	}
	want := []string{"e-a1", "e-a2", "e-b"}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("按歌手排序结果不符: got=%v want=%v", got, want)
		}
	}
}
