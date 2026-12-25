package store

import (
	"context"
	"database/sql"
	"errors"
)

// PublishStream 用事务替换完整的播放资源，避免新清单短暂指向旧媒体。
func (s *Store) PublishStream(ctx context.Context, entryID, fileID, mediaID, manifestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM media_streams WHERE file_id=?", fileID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO media_streams(file_id,media_file_id,manifest_file_id)
 SELECT ?,?,? WHERE EXISTS(SELECT 1 FROM media_relations WHERE entry_id=? AND file_id=? AND source='transcoded')`, fileID, mediaID, manifestID, entryID, fileID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// StreamPaths 同时匹配副本和具体封装版本，拒绝向旧清单提供新版本的字节区间。
func (s *Store) StreamPaths(ctx context.Context, fileID, mediaID string) (string, string, error) {
	var manifest, media string
	err := s.db.QueryRowContext(ctx, `SELECT p.storage_path,m.storage_path FROM media_streams s
 JOIN files p ON p.id=s.manifest_file_id JOIN files m ON m.id=s.media_file_id
 WHERE s.file_id=? AND s.media_file_id=?`, fileID, mediaID).Scan(&manifest, &media)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return manifest, media, err
}
