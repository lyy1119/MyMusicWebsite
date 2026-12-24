package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// SQLite 的 IF NOT EXISTS 不会更新同名旧索引。仅在定义不一致时执行修复。
func (s *Store) repairRelationIndexes(ctx context.Context) error {
	var table, single, audio string
	err := s.db.QueryRowContext(ctx, `SELECT sql,
 COALESCE((SELECT sql FROM sqlite_master WHERE type='index' AND name='ux_relations_single'),''),
 COALESCE((SELECT sql FROM sqlite_master WHERE type='index' AND name='ux_relations_audio'),'')
 FROM sqlite_master WHERE type='table' AND name='media_relations'`).Scan(&table, &single, &audio)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	normalize := func(ddl string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(ddl, "IF NOT EXISTS ", "")), "")
	}
	fixSingle := strings.Contains(table, "cover_medium") && normalize(single) != normalize(singleRelationIndex)
	fixAudio := strings.Contains(table, "original_quality") && normalize(audio) != normalize(audioRelationIndex)
	if !fixSingle && !fixAudio {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if fixSingle {
		// 先保证删除触发器存在。只清理旧索引遗漏的中图，保留最近写入的一条。
		for _, stmt := range relationTriggerDDL {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_relations WHERE rowid IN (
 SELECT rid FROM (
 SELECT rowid AS rid, ROW_NUMBER() OVER (PARTITION BY entry_id ORDER BY created_at DESC,rowid DESC) AS n
 FROM media_relations WHERE role='cover_medium'
 ) WHERE n>1)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DROP INDEX IF EXISTS ux_relations_single"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, singleRelationIndex); err != nil {
			return err
		}
	}
	if fixAudio {
		if _, err := tx.ExecContext(ctx, "DROP INDEX IF EXISTS ux_relations_audio"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, audioRelationIndex); err != nil {
			return err
		}
	}
	return tx.Commit()
}
