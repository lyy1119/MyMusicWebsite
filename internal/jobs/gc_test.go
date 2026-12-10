package jobs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "gc.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestDrainRemovesOrphanFile 验证 GC 会删除无引用的物理文件。
func TestDrainRemovesOrphanFile(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	root := t.TempDir()

	rel := "ab/cd/deadbeef.mp3"
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	owner := "u-1"
	if _, err := st.CreateUser(ctx, store.User{
		ID: owner, Handle: "gcuser", Email: "gc@x.cn", Role: "admin", Status: "active",
		UploadLimitBytes: -1,
	}, "hash"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	file, err := st.CreateFile(ctx, store.File{
		ID: "file-gc", SHA256: "sha-gc", SizeBytes: 5, MimeType: "audio/mpeg",
		Kind: "audio", StoragePath: rel, UploadedBy: &owner,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}

	if _, err := st.EnqueueGCOrphans(ctx, 0); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	worker := NewGCWorker(st, root, quietLogger())
	worker.Drain(ctx)

	if _, err := os.Stat(abs); !os.IsNotExist(err) {
		t.Fatalf("孤儿文件应被删除，stat err=%v", err)
	}
	if _, err := st.GetFile(ctx, file.ID); err == nil {
		t.Fatal("孤儿文件的数据库行应被清理")
	}
}

// TestDrainKeepsReferencedFile 验证被引用的文件不会被误删。
func TestDrainKeepsReferencedFile(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	root := t.TempDir()

	rel := "ab/cd/beef.mp3"
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	owner := "u-2"
	if _, err := st.CreateUser(ctx, store.User{
		ID: owner, Handle: "gcuser2", Email: "gc2@x.cn", Role: "admin", Status: "active",
		UploadLimitBytes: -1,
	}, "hash"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	file, err := st.CreateFile(ctx, store.File{
		ID: "file-keep", SHA256: "sha-keep", SizeBytes: 5, MimeType: "audio/mpeg",
		Kind: "audio", StoragePath: rel, UploadedBy: &owner,
	})
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	// 建立引用，使 ref_count=1
	if _, err := st.CreateEntry(ctx, store.Entry{
		ID: "entry-keep", Kind: "song", Title: "keep", OwnerID: owner,
		Visibility: "private", Status: "ready",
	}, []store.NewRelation{
		{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
	}); err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 即便直接入队一条 gc 任务，执行时也会因 ref_count>0 而取消
	if err := st.EnqueueJob(ctx, "gc_file", "", file.ID, map[string]string{"storage_path": rel}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	worker := NewGCWorker(st, root, quietLogger())
	worker.Drain(ctx)

	if _, err := os.Stat(abs); err != nil {
		t.Fatalf("有引用的文件不应被删除: %v", err)
	}
	if _, err := st.GetFile(ctx, file.ID); err != nil {
		t.Fatalf("有引用的文件行应保留: %v", err)
	}
}
