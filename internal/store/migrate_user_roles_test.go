package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// oldUsersDDL 是移除听众角色之前的 users 表定义。
const oldUsersDDL = `CREATE TABLE users (
    id                  TEXT PRIMARY KEY,
    handle              TEXT NOT NULL COLLATE NOCASE UNIQUE,
    email               TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name        TEXT,
    role                TEXT NOT NULL DEFAULT 'audience'
                        CHECK (role IN ('admin', 'user', 'audience')),
    password_hash       TEXT,
    password_updated_at INTEGER,
    totp_secret         TEXT,
    totp_enabled        INTEGER NOT NULL DEFAULT 0 CHECK (totp_enabled IN (0, 1)),
    upload_limit_bytes  INTEGER NOT NULL DEFAULT -1 CHECK (upload_limit_bytes >= -1),
    upload_used_bytes   INTEGER NOT NULL DEFAULT 0  CHECK (upload_used_bytes  >= 0),
    status              TEXT NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending', 'active', 'suspended')),
    password_change_locked INTEGER NOT NULL DEFAULT 0 CHECK (password_change_locked IN (0, 1)),
    last_login_at       INTEGER,
    created_at          INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at          INTEGER NOT NULL DEFAULT (unixepoch()),
    CHECK (role <> 'audience' OR upload_limit_bytes = 0),
    CHECK (upload_used_bytes = 0 OR upload_limit_bytes = -1 OR upload_used_bytes <= upload_limit_bytes),
    CHECK (totp_enabled = 0 OR totp_secret IS NOT NULL)
)`

func readSchema(t *testing.T) string {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	return string(schema)
}

// downgradeUsersTable 在测试库里把 users 表还原成旧结构（含 audience 角色）。
func downgradeUsersTable(t *testing.T, st *Store) {
	t.Helper()
	ctx := context.Background()
	if _, err := st.db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatalf("foreign_keys off: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TABLE users`); err != nil {
		t.Fatalf("drop users: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, oldUsersDDL); err != nil {
		t.Fatalf("old users ddl: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`CREATE INDEX IF NOT EXISTS ix_users_role_status ON users(role, status)`); err != nil {
		t.Fatalf("old index: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		t.Fatalf("foreign_keys on: %v", err)
	}
}

// TestMigrateUserRolesRefusesAudience 验证旧库仍有听众用户时迁移中止并给出升级指引，且不改动数据。
func TestMigrateUserRolesRefusesAudience(t *testing.T) {
	st := newTestStore(t)
	downgradeUsersTable(t, st)
	ctx := context.Background()
	if _, err := st.db.ExecContext(ctx, `INSERT INTO users(id, handle, email, role, status, upload_limit_bytes)
		VALUES ('u-aud','aud1','aud1@x.cn','audience','active',0)`); err != nil {
		t.Fatalf("insert audience: %v", err)
	}

	err := st.migrateUserRoles(ctx)
	if err == nil || !strings.Contains(err.Error(), "audience") {
		t.Fatalf("应提示旧听众账号需先处理，实际 %v", err)
	}
	var count int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id = 'u-aud' AND role = 'audience'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("迁移失败时不应改动数据: count=%d err=%v", count, err)
	}
}

// TestMigrateUserRolesRemovesAudience 验证清理掉听众后迁移成功，角色约束收紧且默认角色为 user。
func TestMigrateUserRolesRemovesAudience(t *testing.T) {
	st := newTestStore(t)
	downgradeUsersTable(t, st)
	ctx := context.Background()
	// 模拟管理员在旧版本中的处理：把听众改成 user 并保持上传限额为 0
	if _, err := st.db.ExecContext(ctx, `INSERT INTO users(id, handle, email, role, status, upload_limit_bytes)
		VALUES ('u-zero','zero','zero@x.cn','user','active',0),
		       ('u-adm','adm','adm@x.cn','admin','active',-1)`); err != nil {
		t.Fatalf("insert users: %v", err)
	}

	if err := st.migrateUserRoles(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// 新约束不允许 audience
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO users(id, handle, email, role, status) VALUES ('u-bad','bad','bad@x.cn','audience','active')`); err == nil {
		t.Fatal("迁移后仍允许写入 audience 角色")
	}
	// 默认角色是 user
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO users(id, handle, email, status) VALUES ('u-new','new','new@x.cn','active')`); err != nil {
		t.Fatalf("insert without role: %v", err)
	}
	var role string
	if err := st.db.QueryRowContext(ctx, `SELECT role FROM users WHERE id = 'u-new'`).Scan(&role); err != nil || role != "user" {
		t.Fatalf("默认角色应为 user，实际 %q err=%v", role, err)
	}
	// 旧数据保留，配额 0 的账号仍只读
	var limit int64
	if err := st.db.QueryRowContext(ctx, `SELECT upload_limit_bytes FROM users WHERE id = 'u-zero'`).Scan(&limit); err != nil || limit != 0 {
		t.Fatalf("旧用户数据应保留: limit=%d err=%v", limit, err)
	}
	// 其它表对 users 的外键引用不应被改名影响
	var filesDDL string
	if err := st.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'files'`).Scan(&filesDDL); err != nil {
		t.Fatalf("read files ddl: %v", err)
	}
	if !strings.Contains(filesDDL, "REFERENCES users(id)") {
		t.Fatalf("files 的外键引用应仍指向 users: %s", filesDDL)
	}
	// 幂等
	if err := st.migrateUserRoles(ctx); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
}

// TestMigrateUserRolesWiredIntoMigrate 验证完整 Migrate 流程会在旧库上执行该迁移。
func TestMigrateUserRolesWiredIntoMigrate(t *testing.T) {
	st := newTestStore(t)
	downgradeUsersTable(t, st)
	ctx := context.Background()
	if _, err := st.db.ExecContext(ctx, `INSERT INTO users(id, handle, email, role, status, upload_limit_bytes)
		VALUES ('u-aud','aud','aud@x.cn','audience','active',0)`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	// 未清理听众时，完整迁移也应中止
	if err := st.Migrate(ctx, readSchema(t)); err == nil || !strings.Contains(err.Error(), "audience") {
		t.Fatalf("完整迁移应中止并提示听众账号，实际 %v", err)
	}
}
