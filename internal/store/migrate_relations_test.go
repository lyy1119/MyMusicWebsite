package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// 老库（v4）的 media_relations 没有 video_web 角色，
// 启动时应自动重建表并把数据搬过去。
func TestMigrateRelationRolesFromV4(t *testing.T) {
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "v4.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	// 先用 v5 schema 建库，再把 media_relations 降级成 v4 的样子
	if _, err := st.db.ExecContext(ctx, string(schema)); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	v4DDL := `CREATE TABLE media_relations_v4 (
		id TEXT PRIMARY KEY,
		entry_id TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
		file_id TEXT NOT NULL REFERENCES files(id) ON DELETE RESTRICT,
		role TEXT NOT NULL CHECK (role IN ('audio','video','lyrics','cover_large','cover_small')),
		quality TEXT CHECK (quality IN ('fluent','hq','lossless','hires')),
		is_primary INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0,1)),
		source TEXT NOT NULL DEFAULT 'upload' CHECK (source IN ('upload','transcoded','extracted','replaced')),
		derived_from_relation_id TEXT REFERENCES media_relations_v4(id) ON DELETE SET NULL,
		created_at INTEGER NOT NULL DEFAULT (unixepoch())
	)`
	stmts := []string{
		`PRAGMA foreign_keys = OFF`,
		`DROP TABLE media_relations`,
		v4DDL,
		`ALTER TABLE media_relations_v4 RENAME TO media_relations`,
		`PRAGMA foreign_keys = ON`,
	}
	for _, s := range stmts {
		if _, err := st.db.ExecContext(ctx, s); err != nil {
			t.Fatalf("构造 v4 结构失败 (%s): %v", s, err)
		}
	}

	// 造一条 v4 时代的数据
	uid, fid := mkUserAndFile(t, st, "mig")
	if _, err := st.db.ExecContext(ctx, `INSERT INTO media_entries(id, kind, title, owner_id, visibility, status)
		VALUES('e-mig','mv','旧 MV',?,'private','ready')`, uid); err != nil {
		t.Fatalf("insert entry: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO media_relations(id, entry_id, file_id, role, is_primary, source)
		VALUES('r-mig','e-mig',?,'video',1,'upload')`, fid); err != nil {
		t.Fatalf("insert relation: %v", err)
	}

	// 再次 Migrate：应触发重建
	if err := st.Migrate(ctx, string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// 旧数据仍在
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_relations WHERE id='r-mig'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("迁移后旧关联丢失: n=%d err=%v", n, err)
	}

	// 新角色可用
	if err := st.AddRelation(ctx, "e-mig", NewRelation{FileID: fid, Role: "video_web", Source: "transcoded"}); err != nil {
		t.Fatalf("迁移后应能写入 video_web 关联: %v", err)
	}

	// 索引与触发器也重建了：video_web 同角色重复应被唯一索引拦住
	if err := st.AddRelation(ctx, "e-mig", NewRelation{FileID: fid, Role: "video_web", Source: "transcoded"}); err != ErrConflict {
		t.Fatalf("重复 video_web 应冲突，得到 %v", err)
	}
}
