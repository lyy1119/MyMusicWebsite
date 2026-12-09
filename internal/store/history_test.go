package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func newHistoryStore(t *testing.T) *Store {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func TestHistoryUpsertAndFilters(t *testing.T) {
	st := newHistoryStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "h1")

	if _, err := st.CreateEntry(ctx, Entry{
		ID: "e-h1", Kind: "song", Title: "歌", OwnerID: uid, Visibility: "private", Status: "ready",
	}, []NewRelation{{FileID: fid, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}}); err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 首次上报：插入一条，播放次数 1
	if err := st.UpsertHistory(ctx, uid, "e-h1", 1000, 10000, "global", ""); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	recs, total, err := st.ListHistory(ctx, uid, HistoryFilter{Status: "all", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(recs) != 1 {
		t.Fatalf("列表不符: total=%d err=%v", total, err)
	}
	if recs[0].PlayCount != 1 || recs[0].Completed {
		t.Fatalf("首条记录不符: %+v", recs[0])
	}

	// 进度前进：不增加播放次数
	if err := st.UpsertHistory(ctx, uid, "e-h1", 5000, 10000, "global", ""); err != nil {
		t.Fatalf("upsert2: %v", err)
	}
	recs, _, _ = st.ListHistory(ctx, uid, HistoryFilter{Status: "all", Page: 1, PageSize: 10})
	if recs[0].PlayCount != 1 || recs[0].PositionMS != 5000 {
		t.Fatalf("前进不应计数: %+v", recs[0])
	}

	// 进度回退：视为新的一轮播放，次数 +1
	if err := st.UpsertHistory(ctx, uid, "e-h1", 0, 10000, "global", ""); err != nil {
		t.Fatalf("upsert3: %v", err)
	}
	recs, _, _ = st.ListHistory(ctx, uid, HistoryFilter{Status: "all", Page: 1, PageSize: 10})
	if recs[0].PlayCount != 2 {
		t.Fatalf("回退应计一次播放，实际 %d", recs[0].PlayCount)
	}

	// 听完：进度 >= 90% 标记 completed
	if err := st.UpsertHistory(ctx, uid, "e-h1", 9500, 10000, "global", ""); err != nil {
		t.Fatalf("upsert4: %v", err)
	}
	_, done, _ := st.ListHistory(ctx, uid, HistoryFilter{Status: "completed", Page: 1, PageSize: 10})
	_, pending, _ := st.ListHistory(ctx, uid, HistoryFilter{Status: "in_progress", Page: 1, PageSize: 10})
	if done != 1 || pending != 0 {
		t.Fatalf("听完筛选不符: completed=%d in_progress=%d", done, pending)
	}

	// 单条删除 + 清空
	if err := st.DeleteHistoryItem(ctx, uid, "e-h1"); err != nil {
		t.Fatalf("delete item: %v", err)
	}
	if _, total, _ := st.ListHistory(ctx, uid, HistoryFilter{Page: 1, PageSize: 10}); total != 0 {
		t.Fatalf("删除后应为空，实际 %d", total)
	}
	if err := st.UpsertHistory(ctx, uid, "e-h1", 100, 10000, "direct", ""); err != nil {
		t.Fatalf("upsert after delete: %v", err)
	}
	if err := st.ClearHistory(ctx, uid); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, total, _ := st.ListHistory(ctx, uid, HistoryFilter{Page: 1, PageSize: 10}); total != 0 {
		t.Fatalf("清空后应为空，实际 %d", total)
	}
}

func TestEntryOwnerTransfer(t *testing.T) {
	st := newHistoryStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "h2")

	other := "user-other"
	if _, err := st.CreateUser(ctx, User{
		ID: other, Handle: "other", Email: "other@x.cn", Role: "user", Status: "active",
		UploadLimitBytes: -1,
	}, "hash"); err != nil {
		t.Fatalf("create other user: %v", err)
	}

	if _, err := st.CreateEntry(ctx, Entry{
		ID: "e-h2", Kind: "song", Title: "私有歌", OwnerID: uid, Visibility: "private", Status: "ready",
	}, []NewRelation{{FileID: fid, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}}); err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 转移前：other 看不到私有条目
	if _, total, _ := st.ListEntries(ctx, EntryFilter{ViewerID: other, Page: 1, PageSize: 10}); total != 0 {
		t.Fatalf("转移前 other 不应看到，实际 %d", total)
	}

	// 转移归属
	updated, err := st.UpdateEntry(ctx, "e-h2", EntryPatch{OwnerID: &other})
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if updated.OwnerID != other {
		t.Fatalf("归属未更新: %s", updated.OwnerID)
	}

	// 转移后：other 看得到，原所有者看不到
	if _, total, _ := st.ListEntries(ctx, EntryFilter{ViewerID: other, Page: 1, PageSize: 10}); total != 1 {
		t.Fatalf("转移后 other 应看到，实际 %d", total)
	}
	if _, total, _ := st.ListEntries(ctx, EntryFilter{ViewerID: uid, Page: 1, PageSize: 10}); total != 0 {
		t.Fatalf("原所有者不应再看到，实际 %d", total)
	}
}
