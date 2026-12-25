package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// newTestStore 用仓库根的 schema.sql 建一个临时库。
func newTestStore(t *testing.T) *Store {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func TestUserLifecycle(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	u, err := st.CreateUser(ctx, User{
		ID: "u-1", Handle: "alice", Email: "alice@example.com",
		Role: "user", Status: "pending", UploadLimitBytes: -1,
	}, "hash")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if u.ID != "u-1" || u.HasPassword != true {
		t.Fatalf("created user 不符: %+v", u)
	}

	if _, err := st.CreateUser(ctx, User{
		ID: "u-2", Handle: "alice", Email: "other@example.com",
		Role: "user", Status: "pending", UploadLimitBytes: -1,
	}, ""); err != ErrConflict {
		t.Fatalf("重复 handle 应返回冲突，得到 %v", err)
	}

	// 大小写不同的邮箱也应冲突（COLLATE NOCASE）
	if _, err := st.CreateUser(ctx, User{
		ID: "u-3", Handle: "bob", Email: "ALICE@example.com",
		Role: "user", Status: "pending", UploadLimitBytes: -1,
	}, ""); err != ErrConflict {
		t.Fatalf("重复邮箱应返回冲突，得到 %v", err)
	}

	got, pwd, err := st.GetUserForLogin(ctx, "alice@example.com")
	if err != nil || got.ID != "u-1" || pwd != "hash" {
		t.Fatalf("按邮箱登录查询失败: %+v %q %v", got, pwd, err)
	}
	got, _, err = st.GetUserForLogin(ctx, "alice")
	if err != nil || got.ID != "u-1" {
		t.Fatalf("按 handle 登录查询失败: %+v %v", got, err)
	}

	limit := int64(1024)
	role := "audience"
	updated, err := st.UpdateUser(ctx, "u-1", UserPatch{UploadLimitBytes: &limit, Role: &role})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	// 降级为听众时配额被强制归零（schema 的 CHECK 约束要求）
	if updated.Role != "audience" || updated.UploadLimitBytes != 0 {
		t.Fatalf("更新结果不符: %+v", updated)
	}

	items, total, err := st.ListUsers(ctx, UserFilter{Query: "ali", Role: "audience", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("列表过滤不符: total=%d items=%d err=%v", total, len(items), err)
	}

	if err := st.DeleteUser(ctx, "u-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetUser(ctx, "u-1"); err != ErrNotFound {
		t.Fatalf("删除后应不存在，得到 %v", err)
	}
}

func TestSettingsAndAudit(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if settings["site_name"] != "MyMusicWebsite" {
		t.Fatalf("默认站点名不符: %v", settings["site_name"])
	}

	updated, err := st.UpdateSettings(ctx, map[string]any{"site_name": "测试站", "gc_retention_hours": 12}, "")
	if err != nil {
		t.Fatalf("update settings: %v", err)
	}
	if updated["site_name"] != "测试站" {
		t.Fatalf("设置未生效: %v", updated["site_name"])
	}
	if n, ok := updated["gc_retention_hours"].(float64); !ok || n != 12 {
		t.Fatalf("数字设置未按 JSON 解码: %#v", updated["gc_retention_hours"])
	}

	st.InsertAudit(ctx, "", "user.create", "user", "u-9", map[string]any{"handle": "x"}, "127.0.0.1", "ua")
	logs, total, err := st.ListAuditLogs(ctx, AuditFilter{Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(logs) != 1 {
		t.Fatalf("审计日志不符: total=%d err=%v", total, err)
	}
	if logs[0].Action != "user.create" || logs[0].ActorID != nil {
		t.Fatalf("审计字段不符: %+v", logs[0])
	}
}

func TestStats(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	_, _ = st.CreateUser(ctx, User{ID: "a", Handle: "admin1", Email: "a@x.cn", Role: "admin", Status: "active", UploadLimitBytes: -1}, "h")
	_, _ = st.CreateUser(ctx, User{ID: "b", Handle: "user1", Email: "b@x.cn", Role: "user", Status: "pending", UploadLimitBytes: 100}, "")
	_, _ = st.CreateUser(ctx, User{ID: "c", Handle: "aud1", Email: "c@x.cn", Role: "audience", Status: "active", UploadLimitBytes: 0}, "")

	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Users.Total != 3 || stats.Users.Pending != 1 {
		t.Fatalf("用户统计不符: %+v", stats.Users)
	}
	if stats.Users.ByRole["admin"] != 1 || stats.Users.ByRole["audience"] != 1 {
		t.Fatalf("角色统计不符: %+v", stats.Users.ByRole)
	}
}

func TestSeedStreamSettingsOnUpgrade(t *testing.T) {
	st := newTestStore(t)
	ctx := t.Context()
	if _, err := st.db.ExecContext(ctx, "DELETE FROM settings WHERE key LIKE 'stream_%'"); err != nil {
		t.Fatal(err)
	}
	if err := st.seedSettings(ctx); err != nil {
		t.Fatal(err)
	}
	settings, err := st.GetSettings(ctx)
	if err != nil || settings["stream_limit_enabled"] != true || settings["stream_audio_rate"] != 1.2 {
		t.Fatalf("旧库补齐设置失败: %v %v", settings, err)
	}
	if _, err := st.UpdateSettings(ctx, map[string]any{"stream_limit_enabled": false, "stream_audio_rate": 2}, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.seedSettings(ctx); err != nil {
		t.Fatal(err)
	}
	settings, err = st.GetSettings(ctx)
	if err != nil || settings["stream_limit_enabled"] != false || settings["stream_audio_rate"] != float64(2) {
		t.Fatalf("重启覆盖设置: %v %v", settings, err)
	}
}
