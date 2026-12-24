package store

import (
	"context"
	"database/sql"
	"strings"
)

// 单歌曲多 MV：entry_mv_links 表保存「歌曲 ↔ MV」的挂载关系。
//
// 旧的 linked_mv_entry_id / linked_audio_entry_id 字段保留（兼容旧数据与 MV 侧反查），
// 但「歌曲挂了哪些 MV」以本表为准。

// linkedMVsFor 批量查询若干歌曲挂载的 MV（按挂载先后排序）。
func (s *Store) linkedMVsFor(ctx context.Context, songIDs []string) (map[string][]LinkedMV, error) {
	out := make(map[string][]LinkedMV, len(songIDs))
	if len(songIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(songIDs)), ",")
	args := make([]any, 0, len(songIDs))
	for _, id := range songIDs {
		args = append(args, id)
	}
	// 只读取展示字段。按挂载分组，保留无文件的 MV，避免逐条查详情。
	rows, err := s.db.QueryContext(ctx, `SELECT l.song_entry_id, e.id, e.title, e.artist,
        COALESCE(r.role, ''), COALESCE(r.source, ''), COALESCE(r.is_primary, 0),
        f.duration_ms, f.height
        FROM entry_mv_links l JOIN media_entries e ON e.id = l.mv_entry_id
        LEFT JOIN media_relations r ON r.entry_id = e.id AND r.role <> 'lyrics'
        LEFT JOIN files f ON f.id = r.file_id
        WHERE e.deleted_at IS NULL AND l.song_entry_id IN (`+placeholders+`)
        ORDER BY l.created_at ASC, e.created_at ASC, l.rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lastSong string
	var current *LinkedMV
	var best durationChoice
	for rows.Next() {
		var songID, role, source string
		var mv LinkedMV
		var primary bool
		var duration, height sql.NullInt64
		if err := rows.Scan(&songID, &mv.ID, &mv.Title, &mv.Artist, &role, &source, &primary, &duration, &height); err != nil {
			return nil, err
		}
		if current == nil || lastSong != songID || current.ID != mv.ID {
			out[songID] = append(out[songID], mv)
			current = &out[songID][len(out[songID])-1]
			lastSong = songID
			best = durationChoice{}
		}
		switch role {
		case "cover_large":
			current.HasCover = true
		case "video", "video_web", "video_web_720", "video_web_low":
			current.MaxVideoHeight = max(current.MaxVideoHeight, height.Int64)
		}
		best.consider("mv", role, source, primary, intPtr(duration))
		current.DurationMS = best.ms
	}
	return out, rows.Err()
}

// LinkEntryMV 把 MV 挂到歌曲下（已存在则忽略）。
// 同时维护 MV 侧旧的 linked_audio_entry_id 反向指针，便于「MV → 所属歌曲」。
func (s *Store) LinkEntryMV(ctx context.Context, songID, mvID string) error {
	if songID == "" || mvID == "" || songID == mvID {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO entry_mv_links (id, song_entry_id, mv_entry_id)
		VALUES (?,?,?)`, newID(), songID, mvID); err != nil {
		if isUniqueErr(err) {
			return ErrConflict
		}
		return err
	}
	// MV 侧反向指针（一首 MV 只归属一首歌曲）
	if _, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET linked_audio_entry_id = ?, updated_at = unixepoch() WHERE id = ?`, songID, mvID); err != nil {
		return err
	}
	// 歌曲侧旧字段：保持「第一个挂载的 MV」作为兼容值
	if _, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET linked_mv_entry_id = COALESCE(linked_mv_entry_id, ?), updated_at = unixepoch() WHERE id = ?`,
		mvID, songID); err != nil {
		return err
	}
	return tx.Commit()
}

// UnlinkEntryMV 解除某首歌与某个 MV 的挂载（只删这条关系）。
func (s *Store) UnlinkEntryMV(ctx context.Context, songID, mvID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `DELETE FROM entry_mv_links WHERE song_entry_id = ? AND mv_entry_id = ?`,
		songID, mvID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// 清理 MV 的反向指针（如果它还指着这首歌）
	if _, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET linked_audio_entry_id = NULL, updated_at = unixepoch()
		WHERE id = ? AND linked_audio_entry_id = ?`, mvID, songID); err != nil {
		return err
	}
	// 歌曲侧旧字段：若指向被删的这一条，改成剩下的第一个（没有则置空）
	if _, err := tx.ExecContext(ctx, `UPDATE media_entries SET linked_mv_entry_id = (
			SELECT mv_entry_id FROM entry_mv_links WHERE song_entry_id = ? ORDER BY created_at ASC LIMIT 1),
			updated_at = unixepoch()
		WHERE id = ? AND linked_mv_entry_id = ?`, songID, songID, mvID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetSongMVs 覆盖式设置某首歌挂载的 MV（旧 PATCH linked_entry_id 用）。
func (s *Store) SetSongMVs(ctx context.Context, songID string, mvIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 先记下原先挂着的 MV，删掉关系后把它们指向本歌曲的反向指针清掉
	rows, err := tx.QueryContext(ctx, `SELECT mv_entry_id FROM entry_mv_links WHERE song_entry_id = ?`, songID)
	if err != nil {
		return err
	}
	var oldMVs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		oldMVs = append(oldMVs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if _, err := tx.ExecContext(ctx, `DELETE FROM entry_mv_links WHERE song_entry_id = ?`, songID); err != nil {
		return err
	}
	for _, oldID := range oldMVs {
		if _, err := tx.ExecContext(ctx, `UPDATE media_entries
			SET linked_audio_entry_id = NULL, updated_at = unixepoch()
			WHERE id = ? AND linked_audio_entry_id = ?`, oldID, songID); err != nil {
			return err
		}
	}
	for _, mvID := range mvIDs {
		if mvID == "" || mvID == songID {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO entry_mv_links (id, song_entry_id, mv_entry_id)
			VALUES (?,?,?)`, newID(), songID, mvID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE media_entries
			SET linked_audio_entry_id = ?, updated_at = unixepoch() WHERE id = ?`, songID, mvID); err != nil {
			return err
		}
	}
	first := ""
	if len(mvIDs) > 0 {
		first = mvIDs[0]
	}
	if _, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET linked_mv_entry_id = ?, updated_at = unixepoch() WHERE id = ?`, nullStr(first), songID); err != nil {
		return err
	}
	return tx.Commit()
}

// MigrateLegacyMVLinks 把旧的 linked_mv_entry_id 搬进 entry_mv_links（幂等）。
func (s *Store) MigrateLegacyMVLinks(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO entry_mv_links (id, song_entry_id, mv_entry_id)
		SELECT lower(hex(randomblob(16))), e.id, e.linked_mv_entry_id
		FROM media_entries e
		WHERE e.linked_mv_entry_id IS NOT NULL
		  AND EXISTS (SELECT 1 FROM media_entries m WHERE m.id = e.linked_mv_entry_id)`)
	return err
}

// SongIDsForMV 反查 MV 挂在哪些歌曲下（少量使用）。
func (s *Store) SongIDsForMV(ctx context.Context, mvID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT song_entry_id FROM entry_mv_links WHERE mv_entry_id = ? ORDER BY created_at ASC`, mvID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
