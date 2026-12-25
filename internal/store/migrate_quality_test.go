package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// 老库的 media_relations 没有 standard 档位、没有 original_quality 列，
// 启动时应重建表（schema 级），数据原样保留，之后可以写入 standard / 原声标记。
func TestMigrateQualityTiersFromLegacy(t *testing.T) {
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("读取 schema.sql: %v", err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.db.ExecContext(ctx, string(schema)); err != nil {
		t.Fatalf("apply schema: %v", err)
	}

	oldDDL := `CREATE TABLE media_relations_old (
		id TEXT PRIMARY KEY,
		entry_id TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
		file_id TEXT NOT NULL REFERENCES files(id) ON DELETE RESTRICT,
		role TEXT NOT NULL CHECK (role IN ('audio','video','video_web','video_web_720','video_web_low','lyrics','cover_large','cover_medium','cover_small')),
		quality TEXT CHECK (quality IN ('fluent','hq','lossless','hires','lossless_ogg')),
		is_primary INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0,1)),
		source TEXT NOT NULL DEFAULT 'upload' CHECK (source IN ('upload','transcoded','extracted','replaced')),
		derived_from_relation_id TEXT REFERENCES media_relations_old(id) ON DELETE SET NULL,
		created_at INTEGER NOT NULL DEFAULT (unixepoch())
	)`
	for _, s := range []string{
		`PRAGMA foreign_keys = OFF`,
		`DROP TABLE media_relations`,
		oldDDL,
		`ALTER TABLE media_relations_old RENAME TO media_relations`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_audio ON media_relations(entry_id, quality) WHERE role = 'audio'`,
		`PRAGMA foreign_keys = ON`,
	} {
		if _, err := st.db.ExecContext(ctx, s); err != nil {
			t.Fatalf("构造旧结构失败 (%s): %v", s, err)
		}
	}

	uid, fid := mkUserAndFile(t, st, "q")
	if _, err := st.db.ExecContext(ctx, `INSERT INTO media_entries(id, kind, title, owner_id, visibility, status)
		VALUES('e-q','song','旧歌',?,'private','ready')`, uid); err != nil {
		t.Fatalf("insert entry: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO media_relations(id, entry_id, file_id, role, quality, is_primary, source)
		VALUES('r-q','e-q',?,'audio','hq',1,'upload')`, fid); err != nil {
		t.Fatalf("insert relation: %v", err)
	}

	if err := st.Migrate(ctx, string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// 旧数据保留（档位不做数据迁移，仍是 hq）
	entry, err := st.GetEntry(ctx, "e-q")
	if err != nil {
		t.Fatalf("get entry: %v", err)
	}
	if len(entry.Relations) != 1 || derefStr(entry.Relations[0].Quality) != "original" {
		t.Fatalf("旧源音轨对外只显示原声: %+v", entry.Relations)
	}

	// 新档位 standard 可写入
	if err := st.AddRelation(ctx, "e-q", NewRelation{FileID: fid, Role: "audio", Quality: "standard", Source: "transcoded"}); err != nil {
		t.Fatalf("迁移后应能写入 standard 档位: %v", err)
	}
	// 同一档位允许「原声 + 转码产物」并存（Hi-Res 源），同 source 仍唯一
	if err := st.AddRelation(ctx, "e-q", NewRelation{FileID: fid, Role: "audio", Quality: "hq", Source: "upload"}); err != ErrConflict {
		t.Fatalf("同档同 source 应冲突，得到 %v", err)
	}
	if err := st.AddRelation(ctx, "e-q", NewRelation{FileID: fid, Role: "audio", Quality: "hq", Source: "transcoded"}); err != nil {
		t.Fatalf("同档不同 source（原声+转码）应允许: %v", err)
	}
	// 新增的原声值必须通过迁移后的 CHECK 约束
	if _, err := st.db.ExecContext(ctx, "UPDATE media_relations SET quality='original',original_quality=1 WHERE id='r-q'"); err != nil {
		t.Fatal(err)
	}
	entry, _ = st.GetEntry(ctx, "e-q")
	for _, rel := range entry.Relations {
		if rel.ID == "r-q" && !rel.OriginalQuality {
			t.Fatal("原声标记应写入并可读")
		}
	}
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
