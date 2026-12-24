package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// relationTableDDL 与 schema.sql 中 media_relations 的定义保持一致（v5 起支持 video_web）。
const relationTableDDL = `CREATE TABLE media_relations (
    id                      TEXT PRIMARY KEY,
    entry_id                TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    file_id                 TEXT NOT NULL REFERENCES files(id)         ON DELETE RESTRICT,
    role                    TEXT NOT NULL CHECK (role IN ('audio', 'video', 'video_web', 'video_web_720', 'video_web_low', 'lyrics', 'cover_large', 'cover_medium', 'cover_small')),
    quality                 TEXT CHECK (quality IN ('fluent', 'hq', 'lossless', 'hires', 'lossless_ogg')),
    is_primary              INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
    source                  TEXT NOT NULL DEFAULT 'upload'
                            CHECK (source IN ('upload', 'transcoded', 'extracted', 'replaced')),
    derived_from_relation_id TEXT REFERENCES media_relations(id) ON DELETE SET NULL,
    created_at              INTEGER NOT NULL DEFAULT (unixepoch()),
    CHECK (role <> 'audio' OR quality IS NOT NULL),
    CHECK (role =  'audio' OR quality IS NULL)
)`

const singleRelationIndex = `CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_single ON media_relations(entry_id, role)
		WHERE role IN ('video', 'video_web', 'video_web_720', 'video_web_low', 'lyrics', 'cover_large', 'cover_medium', 'cover_small')`

var relationIndexDDL = []string{
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_audio ON media_relations(entry_id, quality) WHERE role = 'audio'`,
	singleRelationIndex,
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_primary ON media_relations(entry_id) WHERE is_primary = 1`,
	`CREATE INDEX IF NOT EXISTS ix_relations_file ON media_relations(file_id)`,
}

var relationTriggerDDL = []string{
	`CREATE TRIGGER IF NOT EXISTS trg_relations_ref_inc
	 AFTER INSERT ON media_relations
	 BEGIN
	     UPDATE files SET ref_count = ref_count + 1, last_ref_at = unixepoch(), orphaned_at = NULL
	      WHERE id = NEW.file_id;
	 END`,
	`CREATE TRIGGER IF NOT EXISTS trg_relations_ref_dec
	 AFTER DELETE ON media_relations
	 BEGIN
	     UPDATE files SET ref_count = MAX(ref_count - 1, 0),
	         orphaned_at = CASE WHEN ref_count <= 1 THEN unixepoch() ELSE orphaned_at END
	      WHERE id = OLD.file_id;
	 END`,
	`CREATE TRIGGER IF NOT EXISTS trg_relations_ref_move
	 AFTER UPDATE OF file_id ON media_relations
	 WHEN OLD.file_id <> NEW.file_id
	 BEGIN
	     UPDATE files SET ref_count = MAX(ref_count - 1, 0),
	         orphaned_at = CASE WHEN ref_count <= 1 THEN unixepoch() ELSE orphaned_at END
	      WHERE id = OLD.file_id;
	     UPDATE files SET ref_count = ref_count + 1, last_ref_at = unixepoch(), orphaned_at = NULL
	      WHERE id = NEW.file_id;
	 END`,
}

// migrateRelationRoles 把旧库的 media_relations 迁移到支持 video_web / cover_medium 的版本。
// SQLite 无法修改 CHECK 约束，只能重建表；数据量小，直接整表搬过去。
func (s *Store) migrateRelationRoles(ctx context.Context) error {
	var ddl sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'media_relations'`).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // 空库还没建表，schema 会建好
	}
	if err != nil {
		return err
	}
	if strings.Contains(ddl.String, "video_web_720") &&
		strings.Contains(ddl.String, "lossless_ogg") &&
		strings.Contains(ddl.String, "cover_medium") {
		return nil // 已经是新结构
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

	if _, err := tx.ExecContext(ctx, `ALTER TABLE media_relations RENAME TO media_relations_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, relationTableDDL); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO media_relations
		(id, entry_id, file_id, role, quality, is_primary, source, derived_from_relation_id, created_at)
		SELECT id, entry_id, file_id, role, quality, is_primary, source, derived_from_relation_id, created_at
		FROM media_relations_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE media_relations_v4`); err != nil {
		return err
	}
	for _, stmt := range relationIndexDDL {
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
