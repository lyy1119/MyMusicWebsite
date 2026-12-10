package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestFileRefCountAndOrphan 验证引用计数触发器、孤儿标记与安全删除。
func TestFileRefCountAndOrphan(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "gc1")

	file, err := st.GetFile(ctx, fid)
	if err != nil {
		t.Fatalf("get file: %v", err)
	}
	if file.RefCount != 0 {
		t.Fatalf("新文件 ref_count 应为 0，实际 %d", file.RefCount)
	}

	title := "待删除"
	entry, err := st.CreateEntry(ctx, Entry{
		ID: "entry-gc", Kind: "song", Title: title, OwnerID: uid,
		Visibility: "private", Status: "ready",
	}, []NewRelation{{FileID: fid, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	file, err = st.GetFile(ctx, fid)
	if err != nil {
		t.Fatalf("get file: %v", err)
	}
	if file.RefCount != 1 {
		t.Fatalf("关联后 ref_count 应为 1，实际 %d", file.RefCount)
	}

	// 有引用时不允许删除物理文件
	if _, deleted, err := st.DeleteFileIfOrphan(ctx, fid); err != nil || deleted {
		t.Fatalf("有引用时不应删除: deleted=%v err=%v", deleted, err)
	}

	// 条目删除后引用归零，并写入 orphaned_at
	if err := st.DeleteEntry(ctx, entry.ID); err != nil {
		t.Fatalf("delete entry: %v", err)
	}
	file, err = st.GetFile(ctx, fid)
	if err != nil {
		t.Fatalf("get file: %v", err)
	}
	if file.RefCount != 0 {
		t.Fatalf("删除条目后 ref_count 应为 0，实际 %d", file.RefCount)
	}

	if _, deleted, err := st.DeleteFileIfOrphan(ctx, fid); err != nil {
		t.Fatalf("delete orphan: %v", err)
	} else if !deleted {
		t.Fatal("引用归零后应删除成功")
	}
	if _, err := st.GetFile(ctx, fid); err == nil {
		t.Fatal("文件行应已被删除")
	}
}

// TestEnqueueGCOrphans 验证孤儿任务入队规则（保留期内的不重复入队）。
func TestEnqueueGCOrphans(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	_, fid := mkUserAndFile(t, st, "gc2")

	// 刚创建、从未被引用的文件：保留期 24h 内不应入队
	if n, err := st.EnqueueGCOrphans(ctx, 24); err != nil {
		t.Fatalf("enqueue: %v", err)
	} else if n != 0 {
		t.Fatalf("保留期内不应入队，实际 %d", n)
	}

	// 保留期设为 0：任何未引用文件都应入队一次
	n, err := st.EnqueueGCOrphans(ctx, 0)
	if err != nil {
		t.Fatalf("enqueue(0): %v", err)
	}
	if n != 1 {
		t.Fatalf("应入队 1 条，实际 %d", n)
	}

	// 再跑一次不应重复入队
	if n, err := st.EnqueueGCOrphans(ctx, 0); err != nil {
		t.Fatalf("enqueue again: %v", err)
	} else if n != 0 {
		t.Fatalf("重复入队应为 0，实际 %d", n)
	}

	_ = fid
}

// TestJobClaimAndFinish 验证任务抢占与完成标记。
func TestJobClaimAndFinish(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	_, fid := mkUserAndFile(t, st, "gc5")
	if err := st.EnqueueJob(ctx, "gc_file", "", fid, map[string]string{"path": "ab/cd"}); err != nil {
		t.Fatalf("enqueue job: %v", err)
	}

	job, err := st.ClaimJob(ctx, []string{"transcode"})
	if err == nil {
		t.Fatalf("不同类型不应被抢占: %+v", job)
	}

	job, err = st.ClaimJob(ctx, []string{"gc_file"})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if job.ID == "" || job.Status != "running" {
		t.Fatalf("抢占结果不符: %+v", job)
	}

	// 已抢占的任务不会被再次抢占
	if _, err := st.ClaimJob(ctx, []string{"gc_file"}); err == nil {
		t.Fatal("同一任务不应被二次抢占")
	}

	payload, err := st.JobPayload(ctx, job.ID)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	if !strings.Contains(payload, `"path":"ab/cd"`) {
		t.Fatalf("payload 不符: %s", payload)
	}

	if err := st.FinishJob(ctx, job.ID, "succeeded", ""); err != nil {
		t.Fatalf("finish: %v", err)
	}
}

// TestFileDedupBySHA 验证同一 SHA-256 不会被重复插入。
func TestFileDedupBySHA(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	uid, _ := mkUserAndFile(t, st, "gc3")

	_, err := st.CreateFile(ctx, File{
		ID: "file-dup", SHA256: "shagc3", SizeBytes: 1, MimeType: "audio/mpeg",
		Kind: "audio", StoragePath: "dup", UploadedBy: &uid,
	})
	if err == nil {
		t.Fatal("重复 SHA-256 应触发唯一约束错误")
	}

	if _, err := st.GetFileBySHA(ctx, "shagc3"); err != nil {
		t.Fatalf("按哈希查询应命中: %v", err)
	}
}

// TestUpdateUserPasswordHash 验证密码哈希的写入与清空。
func TestUpdateUserPasswordHash(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	if _, err := st.CreateUser(ctx, User{
		ID: "u-pw", Handle: "pwuser", Email: "pw@x.cn", Role: "user", Status: "active",
		UploadLimitBytes: -1,
	}, ""); err != nil {
		t.Fatalf("create user: %v", err)
	}
	u, err := st.GetUser(ctx, "u-pw")
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if u.HasPassword {
		t.Fatal("新建时不应有密码")
	}

	hash := "argon2id$hash"
	updated, err := st.UpdateUser(ctx, "u-pw", UserPatch{PasswordHash: &hash})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !updated.HasPassword {
		t.Fatal("写入密码后 has_password 应为 true")
	}

	empty := ""
	updated, err = st.UpdateUser(ctx, "u-pw", UserPatch{PasswordHash: &empty})
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if updated.HasPassword {
		t.Fatal("清空密码后 has_password 应为 false")
	}
}

// TestOrphanedAtSetOnRefZero 验证触发器写入 orphaned_at 的时间戳。
func TestOrphanedAtSetOnRefZero(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	uid, fid := mkUserAndFile(t, st, "gc4")

	entry, err := st.CreateEntry(ctx, Entry{
		ID: "entry-orphan", Kind: "song", Title: "x", OwnerID: uid,
		Visibility: "private", Status: "ready",
	}, []NewRelation{{FileID: fid, Role: "cover_large", Source: "upload"}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.DeleteEntry(ctx, entry.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	var orphanedAt *int64
	err = st.db.QueryRowContext(ctx, `SELECT orphaned_at FROM files WHERE id = ?`, fid).Scan(&orphanedAt)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if orphanedAt == nil {
		t.Fatal("引用归零后 orphaned_at 应被写入")
	}
	if *orphanedAt > time.Now().Unix()+5 {
		t.Fatalf("orphaned_at 时间不合理: %d", *orphanedAt)
	}
}
