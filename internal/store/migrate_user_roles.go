package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// usersTableDDL 与 schema.sql 中 users 的定义保持一致：角色只有 admin / user。
func usersTableDDL(table string) string {
	return fmt.Sprintf(`CREATE TABLE %s (
    id                  TEXT PRIMARY KEY,
    handle              TEXT NOT NULL COLLATE NOCASE UNIQUE,
    email               TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name        TEXT,
    role                TEXT NOT NULL DEFAULT 'user'
                        CHECK (role IN ('admin', 'user')),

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

    CHECK (upload_used_bytes = 0 OR upload_limit_bytes = -1 OR upload_used_bytes <= upload_limit_bytes),
    CHECK (totp_enabled = 0 OR totp_secret IS NOT NULL)
)`, table)
}

// migrateUserRoles 把旧库 users 的 role CHECK 从 ('admin', 'user', 'audience') 收紧为
// ('admin', 'user')，同时去掉「audience 的配额必须为 0」的约束。
//
// 听众角色已移除（上传权限改由 upload_limit_bytes 控制）。旧库里的 audience 账号不做自动迁移：
// 升级前需先在旧版本中把它们改成 user 并把上传限额设为 0，或删除这些账号；否则这里会中止并提示。
func (s *Store) migrateUserRoles(ctx context.Context) error {
	var ddl sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'users'`).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.Contains(ddl.String, "'audience'") {
		return nil // 已经是只允许 admin / user 的结构
	}
	var audience int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role = 'audience'`).Scan(&audience); err != nil {
		return err
	}
	if audience > 0 {
		return fmt.Errorf("存在 %d 个听众（audience）角色用户：请先在旧版本中将其改为 user 且上传限额设为 0，"+
			"或删除这些账户后再升级", audience)
	}

	// 外键开关是连接级的，固定使用一个连接完成重建；同时用「先建新表、复制、删旧表、
	// 再改名」的方式避免改其它表对 users 的 REFERENCES 引用。
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`) }()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, usersTableDDL("users_new")); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO users_new
		(id, handle, email, display_name, role, password_hash, password_updated_at,
		 totp_secret, totp_enabled, upload_limit_bytes, upload_used_bytes, status,
		 password_change_locked, last_login_at, created_at, updated_at)
		SELECT id, handle, email, display_name, role, password_hash, password_updated_at,
		       totp_secret, totp_enabled, upload_limit_bytes, upload_used_bytes, status,
		       password_change_locked, last_login_at, created_at, updated_at
		FROM users`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE users`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE users_new RENAME TO users`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`CREATE INDEX IF NOT EXISTS ix_users_role_status ON users(role, status)`); err != nil {
		return err
	}
	return tx.Commit()
}
