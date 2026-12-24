package store

import (
	"context"
	"fmt"
)

// ReplaceCoverRelations 将封面作为一组替换。空集合用于移除，旧作品可只提供大图。
// 文件准备在事务外完成。删除、插入及触发器更新的引用计数一起提交。
func (s *Store) ReplaceCoverRelations(ctx context.Context, entryID string, rels []NewRelation) error {
	hasLarge := false
	for _, rel := range rels {
		switch rel.Role {
		case "cover_large":
			hasLarge = true
		case "cover_medium", "cover_small":
		default:
			return fmt.Errorf("非封面关联 %q", rel.Role)
		}
	}
	if len(rels) > 0 && !hasLarge {
		return fmt.Errorf("封面缺少大图")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_relations WHERE entry_id=? AND role IN ('cover_large','cover_medium','cover_small')`, entryID); err != nil {
		return err
	}
	for _, rel := range rels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_relations(id,entry_id,file_id,role,source) VALUES(?,?,?,?,?)`, newID(), entryID, rel.FileID, rel.Role, rel.Source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AddMediumForLarge 防止渲染过程中已更换或移除的大图挂回旧中图。
func (s *Store) AddMediumForLarge(ctx context.Context, entryID, largeID, mediumID string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO media_relations(id,entry_id,file_id,role,source)
 SELECT ?,entry_id,?,'cover_medium','replaced' FROM media_relations
 WHERE entry_id=? AND role='cover_large' AND file_id=?
 AND NOT EXISTS (SELECT 1 FROM media_relations WHERE entry_id=? AND role='cover_medium')`, newID(), mediumID, entryID, largeID, entryID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
