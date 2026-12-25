package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func (s *Store) relationsFor(ctx context.Context, entryIDs []string) (map[string][]Relation, error) {
	out := map[string][]Relation{}
	if len(entryIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(entryIDs)), ",")
	args := make([]any, 0, len(entryIDs))
	for _, id := range entryIDs {
		args = append(args, id)
	}

	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.entry_id, r.role, r.quality, r.is_primary,
		r.source, r.original_quality, r.created_at, COALESCE(h.media_file_id,''), `+qualifiedFileColumns("f")+`
		FROM media_relations r JOIN files f ON f.id = r.file_id LEFT JOIN media_streams h ON h.file_id=f.id
		WHERE r.entry_id IN (`+placeholders+`)
		ORDER BY CASE r.role
			WHEN 'audio' THEN 0 WHEN 'video' THEN 1 WHEN 'lyrics' THEN 2
			WHEN 'cover_large' THEN 3 ELSE 4 END,
			r.quality DESC, r.created_at ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var entryID string
		var rel Relation
		var quality sql.NullString
		var isPrimary int64
		var f File
		var original, uploader, codec sql.NullString
		var duration, bitrate, sampleRate, bits, channels, width, height sql.NullInt64

		var originalQuality int64
		if err := rows.Scan(&rel.ID, &entryID, &rel.Role, &quality, &isPrimary, &rel.Source, &originalQuality, &rel.CreatedAt, &rel.StreamID,
			&f.ID, &f.SHA256, &f.SizeBytes, &f.MimeType, &f.Kind, &f.StoragePath,
			&original, &uploader, &f.RefCount, &duration, &bitrate, &codec,
			&sampleRate, &bits, &channels, &width, &height, &f.CreatedAt); err != nil {
			return nil, err
		}
		rel.Quality = strPtr(quality)
		rel.IsPrimary = isPrimary == 1
		rel.OriginalQuality = originalQuality != 0
		// 旧库里的源音轨仍可能写着普通档位。兼容读取，不破坏旧关联或唯一索引。
		if rel.Role == "audio" && rel.Source != "transcoded" {
			originalTier := "original"
			rel.Quality = &originalTier
			rel.OriginalQuality = true
		}
		f.OriginalName = strPtr(original)
		f.UploadedBy = strPtr(uploader)
		f.Codec = strPtr(codec)
		f.DurationMS = intPtr(duration)
		f.BitrateKbps = intPtr(bitrate)
		f.SampleRate = intPtr(sampleRate)
		f.BitsPerSample = intPtr(bits)
		f.Channels = intPtr(channels)
		f.Width = intPtr(width)
		f.Height = intPtr(height)
		rel.File = f
		out[entryID] = append(out[entryID], rel)
	}
	return out, rows.Err()
}

// fileCols 与 fileColumns 顺序一致，但写成单行便于拼接表别名。
const fileCols = "id,sha256,size_bytes,mime_type,kind,storage_path,original_name,uploaded_by," +
	"ref_count,duration_ms,bitrate_kbps,codec,sample_rate,bits_per_sample,channels,width,height,created_at"

func qualifiedFileColumns(alias string) string {
	parts := strings.Split(fileCols, ",")
	for i := range parts {
		parts[i] = alias + "." + parts[i]
	}
	return strings.Join(parts, ", ")
}

// AddRelation 给已存在的条目追加一条关联（例如转码完成后补 video_web）。
func (s *Store) AddRelation(ctx context.Context, entryID string, rel NewRelation) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO media_relations
		(id, entry_id, file_id, role, quality, is_primary, source, original_quality)
		VALUES (?,?,?,?,?,?,?,?)`,
		newID(), entryID, rel.FileID, rel.Role, nullStr(rel.Quality), boolToInt(rel.IsPrimary), rel.Source,
		boolToInt(rel.OriginalQuality))
	if err != nil && isUniqueErr(err) {
		return ErrConflict
	}
	return err
}

// DeleteEntryRelationsByRole 删除某条目下指定角色的关联（触发引用计数递减）。
func (s *Store) DeleteEntryRelationsByRole(ctx context.Context, entryID, role string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM media_relations WHERE entry_id = ? AND role = ?`, entryID, role)
	return err
}

// LinkEntries 建立 歌曲 ↔ MV 的一对一双向关联。
// 语义：song.linked_mv_entry_id = mv.id，mv.linked_audio_entry_id = song.id。
func (s *Store) LinkEntries(ctx context.Context, songID, mvID string) error {
	if songID == "" || mvID == "" {
		return errors.New("store: 关联两端不能为空")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 清掉双方原先的反向指针，保证一对一
	var oldMV, oldSong sql.NullString
	_ = tx.QueryRowContext(ctx, `SELECT linked_mv_entry_id FROM media_entries WHERE id = ?`, songID).Scan(&oldMV)
	_ = tx.QueryRowContext(ctx, `SELECT linked_audio_entry_id FROM media_entries WHERE id = ?`, mvID).Scan(&oldSong)
	if oldMV.Valid && oldMV.String != mvID {
		if _, err := tx.ExecContext(ctx, `UPDATE media_entries SET linked_audio_entry_id = NULL WHERE id = ?`, oldMV.String); err != nil {
			return err
		}
	}
	if oldSong.Valid && oldSong.String != songID {
		if _, err := tx.ExecContext(ctx, `UPDATE media_entries SET linked_mv_entry_id = NULL WHERE id = ?`, oldSong.String); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET linked_mv_entry_id = ?, updated_at = unixepoch() WHERE id = ?`, mvID, songID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET linked_audio_entry_id = ?, updated_at = unixepoch() WHERE id = ?`, songID, mvID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteEntryLink 解除两个条目之间的关联（双向清空）。
func (s *Store) DeleteEntryLink(ctx context.Context, entryID, partnerID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range []string{entryID, partnerID} {
		if _, err := tx.ExecContext(ctx, `UPDATE media_entries
			SET linked_mv_entry_id = NULL, linked_audio_entry_id = NULL, updated_at = unixepoch()
			WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReplaceSourceRelation 把条目的「源」关联换成新的文件：旧源关联删除、新文件以
// source='replaced' 重新插入（is_primary=1，保持 primary 唯一索引，标记为原声）。
// 旧的派生转码产物（audio 的 source='transcoded' / 视频三档网页版）**保留不动**。
// 只换索引，不排队转码——换源后的转码由用户自行决定。
// quality 只在 audio 角色时有效（video 必须为 nil）。
func (s *Store) ReplaceSourceRelation(ctx context.Context, entryID, role, fileID string, quality *string, original bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var oldID string
	var oldFile sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id, file_id FROM media_relations
		WHERE entry_id = ? AND role = ? AND source <> 'transcoded'
		ORDER BY is_primary DESC, created_at ASC LIMIT 1`, entryID, role).Scan(&oldID, &oldFile)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if oldFile.String == fileID {
		return ErrConflict // 同一文件不用换
	}

	// 旧的转码产物保留（换源只替换源文件关联）
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_relations WHERE id = ?`, oldID); err != nil {
		return err
	}
	var q any
	if role == "audio" && quality != nil {
		q = *quality
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO media_relations
		(id, entry_id, file_id, role, quality, is_primary, source, original_quality)
		VALUES (?,?,?,?,?,1,'replaced',?)`,
		newID(), entryID, fileID, role, q, boolToInt(original)); err != nil {
		return err
	}
	return tx.Commit()
}

// PublishVariant 在一个事务里核对源、替换单个档位。旧任务不能覆盖换源后的产物。
// 通过既有引用计数触发器管理文件；写入失败时原关联与引用计数一起回滚。
func (s *Store) PublishVariant(ctx context.Context, entryID, sourceID string, rel NewRelation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role := "video"
	if rel.Role == "audio" {
		role = "audio"
		if rel.FileID == sourceID || rel.Quality == "original" {
			return errors.New("不能将原声发布为播放副本")
		}
	}
	var current int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM media_relations r JOIN media_entries e ON e.id=r.entry_id
 WHERE r.entry_id=? AND r.role=? AND r.file_id=? AND r.source<>'transcoded' AND e.deleted_at IS NULL LIMIT 1`, entryID, role, sourceID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM media_relations WHERE entry_id=? AND role=? AND quality IS ? AND source='transcoded'`, entryID, rel.Role, nullStr(rel.Quality)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO media_relations(id,entry_id,file_id,role,quality,source)
 VALUES(?,?,?,?,?,'transcoded')`, newID(), entryID, rel.FileID, rel.Role, nullStr(rel.Quality)); err != nil {
		return err
	}
	return tx.Commit()
}
