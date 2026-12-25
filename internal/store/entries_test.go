package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func newEntriesStore(t *testing.T) *Store {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "entries.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func mkUserAndFile(t *testing.T, st *Store, id string) (string, string) {
	t.Helper()
	ctx := context.Background()
	uid := "user-" + id
	if _, err := st.CreateUser(ctx, User{
		ID: uid, Handle: "u" + id, Email: "u" + id + "@x.cn", Role: "admin", Status: "active",
		UploadLimitBytes: -1,
	}, "hash"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	f, err := st.CreateFile(ctx, File{
		ID: "file-" + id, SHA256: "sha" + id, SizeBytes: 1024, MimeType: "audio/mpeg",
		Kind: "audio", StoragePath: "ab/" + id, UploadedBy: &uid,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	return uid, f.ID
}

func TestEntryLifecycle(t *testing.T) {
	st := newEntriesStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "1")

	title := "夜航星"
	artist := "测试艺术家"
	entry, err := st.CreateEntry(ctx, Entry{
		ID: "entry-1", Kind: "song", Title: title, Artist: &artist,
		OwnerID: uid, Visibility: "private", Status: "ready",
	}, []NewRelation{{FileID: fid, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	if entry.Title != title || len(entry.Relations) != 1 {
		t.Fatalf("创建结果不符: %+v", entry)
	}
	if entry.Relations[0].Quality == nil || *entry.Relations[0].Quality != "original" {
		t.Fatalf("音质关联不符: %+v", entry.Relations[0])
	}

	// 关联写入后引用计数应为 1（触发器维护）
	file, err := st.GetFileBySHA(ctx, "sha1")
	if err != nil {
		t.Fatalf("get file: %v", err)
	}
	if file.RefCount != 1 {
		t.Fatalf("ref_count 应为 1，实际 %d", file.RefCount)
	}

	// 列表：管理员可见；其他用户按可见性过滤
	items, total, err := st.ListEntries(ctx, EntryFilter{ViewerID: uid, ViewerIsAdmin: true, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("列表不符: total=%d err=%v", total, err)
	}
	if items[0].Relations == nil || len(items[0].Relations) != 1 {
		t.Fatal("列表应带出关联")
	}

	// 非所有者 + private 条目不可见
	_, otherTotal, err := st.ListEntries(ctx, EntryFilter{ViewerID: "someone-else", Page: 1, PageSize: 10})
	if err != nil || otherTotal != 0 {
		t.Fatalf("私有条目不应被他人看到: total=%d err=%v", otherTotal, err)
	}

	// 改成 global 后他人可见
	vis := "global"
	if _, err := st.UpdateEntry(ctx, "entry-1", EntryPatch{Visibility: &vis}); err != nil {
		t.Fatalf("update: %v", err)
	}
	_, otherTotal, _ = st.ListEntries(ctx, EntryFilter{ViewerID: "someone-else", Page: 1, PageSize: 10})
	if otherTotal != 1 {
		t.Fatalf("全局条目应可见，实际 %d", otherTotal)
	}

	// 删除：关联解除 -> ref_count 归零并标记 orphan
	if err := st.DeleteEntry(ctx, "entry-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	file, _ = st.GetFileBySHA(ctx, "sha1")
	if file.RefCount != 0 {
		t.Fatalf("删除后 ref_count 应为 0，实际 %d", file.RefCount)
	}
	if _, err := st.GetEntry(ctx, "entry-1"); err != nil {
		t.Fatalf("软删除后仍应能按 id 取到（带 deleted_at）: %v", err)
	}
}

// 同一实体重复挂同一档音质应被唯一索引拦截；不同实体共用同一文件则 ref_count 累加。
func TestEntryRelationConstraints(t *testing.T) {
	st := newEntriesStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "2")

	// 同一档位若 source 相同仍算重复（Hi-Res 源允许 upload 与 transcoded 同档并存）
	dup := []NewRelation{
		{FileID: fid, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
		{FileID: fid, Role: "audio", Quality: "hq", Source: "upload"},
	}
	if _, err := st.CreateEntry(ctx, Entry{
		ID: "e1", Kind: "song", Title: "dup", OwnerID: uid, Visibility: "private", Status: "ready",
	}, dup); err == nil {
		t.Fatal("同一实体重复同档音质应失败")
	}

	// 失败的事务不应留下脏数据
	_, total, err := st.ListEntries(ctx, EntryFilter{ViewerID: uid, ViewerIsAdmin: true, Page: 1, PageSize: 10})
	if err != nil || total != 0 {
		t.Fatalf("失败的事务应回滚: total=%d err=%v", total, err)
	}

	// 两个实体共用同一文件 -> ref_count = 2
	rels := []NewRelation{{FileID: fid, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}}
	for _, id := range []string{"e2", "e3"} {
		if _, err := st.CreateEntry(ctx, Entry{
			ID: id, Kind: "song", Title: "t", OwnerID: uid, Visibility: "private", Status: "ready",
		}, rels); err != nil {
			t.Fatalf("创建 %s: %v", id, err)
		}
	}
	file, _ := st.GetFileBySHA(ctx, "sha2")
	if file.RefCount != 2 {
		t.Fatalf("共用文件的 ref_count 应为 2，实际 %d", file.RefCount)
	}
}
