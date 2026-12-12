package store

import (
	"context"
	"database/sql"
	"strings"
)

// HistoryRecord 是「收听历史」的一行：每人每曲一条，记录进度与次数。
type HistoryRecord struct {
	EntryID      string  `json:"entry_id"`
	Title        string  `json:"title"`
	Artist       *string `json:"artist"`
	Kind         string  `json:"kind"`
	DurationMS   *int64  `json:"duration_ms"`
	LastPlayedAt int64   `json:"last_played_at"`
	PositionMS   int64   `json:"position_ms"`
	PlayCount    int64   `json:"play_count"`
	Completed    bool    `json:"completed"`
	Source       string  `json:"source"`
}

// UpsertHistory 上报播放进度。首次上报插入；再次上报更新进度，
// 若进度回退（换了一轮播放）则计一次新的播放。
//
// forceCompleted 为 true 时无条件标记为已完成 —— 用于「切歌/循环/随机切到下一首」
// 这类场景：上一首不该留下半截的续播点，但收听记录仍然保留。
func (s *Store) UpsertHistory(ctx context.Context, userID, entryID string, positionMS, durationMS int64, source, playlistID string, forceCompleted ...bool) error {
	if source == "" {
		source = "direct"
	}
	completed := 0
	if durationMS > 0 && positionMS*10 >= durationMS*9 {
		completed = 1
	}
	if len(forceCompleted) > 0 && forceCompleted[0] {
		completed = 1
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO listen_history
		(id, user_id, entry_id, last_played_at, position_ms, total_played_ms, play_count, completed, last_source, playlist_id)
		VALUES (?,?,?,unixepoch(),?,?,1,?,?,?)
		ON CONFLICT(user_id, entry_id) DO UPDATE SET
			last_played_at  = unixepoch(),
			total_played_ms = total_played_ms + excluded.position_ms - position_ms,
			position_ms     = excluded.position_ms,
			completed       = excluded.completed,
			last_source     = excluded.last_source,
			playlist_id     = excluded.playlist_id,
			play_count      = play_count + CASE WHEN excluded.position_ms < position_ms THEN 1 ELSE 0 END`,
		newID(), userID, entryID, positionMS, positionMS, completed, source, nullStr(playlistID))
	return err
}

type HistoryFilter struct {
	Status   string // all | completed | in_progress
	Page     int
	PageSize int
}

// ListHistory 按最近收听倒序返回，附带条目基础信息与主音轨时长。
func (s *Store) ListHistory(ctx context.Context, userID string, f HistoryFilter) ([]HistoryRecord, int64, error) {
	where := []string{"h.user_id = ?"}
	args := []any{userID}
	switch f.Status {
	case "completed":
		where = append(where, "h.completed = 1")
	case "in_progress":
		where = append(where, "h.completed = 0")
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM listen_history h WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	rows, err := s.db.QueryContext(ctx, `SELECT h.entry_id, h.last_played_at, h.position_ms, h.play_count,
			h.completed, h.last_source, e.title, e.artist, e.kind,
			(SELECT f.duration_ms FROM media_relations r JOIN files f ON f.id = r.file_id
			  WHERE r.entry_id = e.id AND r.role = 'audio'
			  ORDER BY r.is_primary DESC, r.created_at ASC LIMIT 1) AS duration_ms
		FROM listen_history h
		JOIN media_entries e ON e.id = h.entry_id AND e.deleted_at IS NULL
		WHERE `+cond+`
		ORDER BY h.last_played_at DESC, h.entry_id ASC
		LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]HistoryRecord, 0, size)
	for rows.Next() {
		var r HistoryRecord
		var artist sql.NullString
		var completed int64
		var duration sql.NullInt64
		if err := rows.Scan(&r.EntryID, &r.LastPlayedAt, &r.PositionMS, &r.PlayCount,
			&completed, &r.Source, &r.Title, &artist, &r.Kind, &duration); err != nil {
			return nil, 0, err
		}
		r.Artist = strPtr(artist)
		r.Completed = completed == 1
		r.DurationMS = intPtr(duration)
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Store) DeleteHistoryItem(ctx context.Context, userID, entryID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM listen_history WHERE user_id = ? AND entry_id = ?`, userID, entryID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ClearHistory(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM listen_history WHERE user_id = ?`, userID)
	return err
}
