package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// relationTableDDLv5：音质档位新增 standard（标准 128-192kbps），并记录原始文件是否被
// 标记为「原声」（码率没落在任何档位区间时的相邻更低档）。
const relationTableDDLv5 = `CREATE TABLE media_relations (
    id                      TEXT PRIMARY KEY,
    entry_id                TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    file_id                 TEXT NOT NULL REFERENCES files(id)         ON DELETE RESTRICT,
    role                    TEXT NOT NULL CHECK (role IN ('audio', 'video', 'video_web', 'video_web_720', 'video_web_low', 'lyrics', 'cover_large', 'cover_medium', 'cover_small')),
    quality                 TEXT CHECK (quality IN ('fluent', 'standard', 'hq', 'lossless', 'hires', 'lossless_ogg')),
    is_primary              INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
    source                  TEXT NOT NULL DEFAULT 'upload'
                            CHECK (source IN ('upload', 'transcoded', 'extracted', 'replaced')),
    original_quality        INTEGER NOT NULL DEFAULT 0 CHECK (original_quality IN (0, 1)),
    derived_from_relation_id TEXT REFERENCES media_relations(id) ON DELETE SET NULL,
    created_at              INTEGER NOT NULL DEFAULT (unixepoch()),
    CHECK (role <> 'audio' OR quality IS NOT NULL),
    CHECK (role =  'audio' OR quality IS NULL)
)`

// relationIndexDDLv5：同一档位允许「原声 + 转码产物」并存（Hi-Res 源会再转一个 1500kbps 的 Hi-Res），
// 因此唯一键加上 source。
var relationIndexDDLv5 = []string{
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_audio ON media_relations(entry_id, quality, source) WHERE role = 'audio'`,
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_single ON media_relations(entry_id, role)
		WHERE role IN ('video', 'video_web', 'video_web_720', 'video_web_low', 'lyrics', 'cover_large', 'cover_medium', 'cover_small')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_primary ON media_relations(entry_id) WHERE is_primary = 1`,
	`CREATE INDEX IF NOT EXISTS ix_relations_file ON media_relations(file_id)`,
}

// migrateQualityTiers 把旧库的 media_relations 升级到「standard 档位 + 原声标记」版本。
// SQLite 不能改 CHECK 约束，只能重建表。
func (s *Store) migrateQualityTiers(ctx context.Context) error {
	var ddl sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'media_relations'`).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // 空库还没建表，schema 会建好
	}
	if err != nil {
		return err
	}
	if strings.Contains(ddl.String, "'standard'") && strings.Contains(ddl.String, "original_quality") {
		// 已是新结构；唯一索引可能还是旧的，幂等重建一次
		_, err := s.db.ExecContext(ctx, relationIndexDDLv5[0])
		return err
	}

	hasOriginal, err := s.hasColumn(ctx, "media_relations", "original_quality")
	if err != nil {
		return err
	}

	if _, err := s.db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = s.db.ExecContext(ctx, `PRAGMA foreign_keys = ON`) }()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `ALTER TABLE media_relations RENAME TO media_relations_v5`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, relationTableDDLv5); err != nil {
		return err
	}
	origCol := "0"
	if hasOriginal {
		origCol = "original_quality"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO media_relations
		(id, entry_id, file_id, role, quality, is_primary, source, original_quality, derived_from_relation_id, created_at)
		SELECT id, entry_id, file_id, role, quality, is_primary, source, `+origCol+`, derived_from_relation_id, created_at
		FROM media_relations_v5`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE media_relations_v5`); err != nil {
		return err
	}
	for _, stmt := range relationIndexDDLv5 {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	for _, stmt := range relationTriggerDDL {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
