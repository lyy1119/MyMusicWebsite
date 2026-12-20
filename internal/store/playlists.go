package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Playlist 对应 playlists 表；条目内容通过 playlist_items 关联。
type Playlist struct {
	ID           string  `json:"id"`
	OwnerID      string  `json:"owner_id"`
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	CoverEntryID *string `json:"cover_entry_id"`
	Kind         string  `json:"kind"`
	ItemCount    int64   `json:"item_count"`
	CreatedAt    int64   `json:"created_at"`
	UpdatedAt    int64   `json:"updated_at"`
}

// PlaylistItem 是歌单里的一行；Entry 由调用方按需填充。
type PlaylistItem struct {
	ID       string  `json:"id"`
	EntryID  string  `json:"entry_id"`
	Position float64 `json:"position"`
	AddedAt  int64   `json:"added_at"`
}

const playlistColumns = `id, owner_id, name, description, cover_entry_id, kind, created_at, updated_at`

func scanPlaylist(sc interface{ Scan(...any) error }) (Playlist, error) {
	var p Playlist
	var desc, cover sql.NullString
	err := sc.Scan(&p.ID, &p.OwnerID, &p.Name, &desc, &cover, &p.Kind, &p.CreatedAt, &p.UpdatedAt)
	p.Description = strPtr(desc)
	p.CoverEntryID = strPtr(cover)
	if err == sql.ErrNoRows {
		return p, ErrNotFound
	}
	return p, err
}

func (s *Store) CreatePlaylist(ctx context.Context, p Playlist) (Playlist, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO playlists(id, owner_id, name, description, cover_entry_id, kind)
		VALUES (?,?,?,?,?,?)`, p.ID, p.OwnerID, p.Name, nullStrPtr(p.Description), nullStrPtr(p.CoverEntryID), p.Kind)
	if err != nil {
		return Playlist{}, err
	}
	return s.GetPlaylist(ctx, p.ID)
}

func (s *Store) GetPlaylist(ctx context.Context, id string) (Playlist, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+playlistColumns+` FROM playlists
		WHERE id = ? AND deleted_at IS NULL`, id)
	p, err := scanPlaylist(row)
	if err != nil {
		return p, err
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM playlist_items WHERE playlist_id = ?`, id).Scan(&p.ItemCount)
	return p, nil
}

// ListPlaylists 返回某人拥有的歌单（收到别人分享的歌单走 share_grants，另行处理）。
func (s *Store) ListPlaylists(ctx context.Context, ownerID string, page, size int) ([]Playlist, int64, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM playlists
		WHERE owner_id = ? AND deleted_at IS NULL`, ownerID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+playlistColumns+` FROM playlists
		WHERE owner_id = ? AND deleted_at IS NULL
		ORDER BY updated_at DESC, created_at DESC LIMIT ? OFFSET ?`, ownerID, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Playlist, 0, size)
	ids := make([]string, 0, size)
	for rows.Next() {
		p, err := scanPlaylist(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// 一次性统计各歌单条目数
	if len(ids) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		args := make([]any, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
		}
		countRows, err := s.db.QueryContext(ctx, `SELECT playlist_id, COUNT(*) FROM playlist_items
			WHERE playlist_id IN (`+placeholders+`) GROUP BY playlist_id`, args...)
		if err != nil {
			return nil, 0, err
		}
		counts := map[string]int64{}
		for countRows.Next() {
			var pid string
			var n int64
			if err := countRows.Scan(&pid, &n); err != nil {
				countRows.Close()
				return nil, 0, err
			}
			counts[pid] = n
		}
		countRows.Close()
		for i := range out {
			out[i].ItemCount = counts[out[i].ID]
		}
	}
	return out, total, nil
}

type PlaylistPatch struct {
	Name         *string
	Description  *string
	CoverEntryID *string
}

func (s *Store) UpdatePlaylist(ctx context.Context, id string, p PlaylistPatch) (Playlist, error) {
	sets := []string{"updated_at = unixepoch()"}
	args := []any{}
	if p.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *p.Name)
	}
	if p.Description != nil {
		sets = append(sets, "description = ?")
		args = append(args, nullStr(*p.Description))
	}
	if p.CoverEntryID != nil {
		sets = append(sets, "cover_entry_id = ?")
		args = append(args, nullStr(*p.CoverEntryID))
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE playlists SET `+strings.Join(sets, ", ")+
		` WHERE id = ? AND deleted_at IS NULL`, args...)
	if err != nil {
		return Playlist{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Playlist{}, ErrNotFound
	}
	return s.GetPlaylist(ctx, id)
}

func (s *Store) DeletePlaylist(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE playlists
		SET deleted_at = unixepoch(), updated_at = unixepoch()
		WHERE id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PlaylistItems 返回歌单条目（按 position 排序），Entry 由调用方填充。
func (s *Store) PlaylistItems(ctx context.Context, playlistID string) ([]PlaylistItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, entry_id, position, added_at
		FROM playlist_items WHERE playlist_id = ? ORDER BY position ASC, added_at ASC`, playlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlaylistItem
	for rows.Next() {
		var it PlaylistItem
		if err := rows.Scan(&it.ID, &it.EntryID, &it.Position, &it.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// AddPlaylistItem 追加条目；position 为空时放到末尾。
func (s *Store) AddPlaylistItem(ctx context.Context, playlistID, entryID, addedBy string, position *float64) (PlaylistItem, error) {
	pos := float64(0)
	if position != nil {
		pos = *position
	} else {
		var maxPos sql.NullFloat64
		if err := s.db.QueryRowContext(ctx, `SELECT MAX(position) FROM playlist_items
			WHERE playlist_id = ?`, playlistID).Scan(&maxPos); err != nil {
			return PlaylistItem{}, err
		}
		if maxPos.Valid {
			pos = maxPos.Float64 + 1
		}
	}

	id := newID()
	_, err := s.db.ExecContext(ctx, `INSERT INTO playlist_items(id, playlist_id, entry_id, position, added_by)
		VALUES (?,?,?,?,?)`, id, playlistID, entryID, pos, nullStr(addedBy))
	if err != nil {
		if isUniqueErr(err) {
			return PlaylistItem{}, ErrConflict
		}
		return PlaylistItem{}, err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE playlists SET updated_at = unixepoch() WHERE id = ?`, playlistID)
	return PlaylistItem{ID: id, EntryID: entryID, Position: pos}, nil
}

func (s *Store) UpdatePlaylistItemPosition(ctx context.Context, playlistID, itemID string, position float64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE playlist_items SET position = ?
		WHERE id = ? AND playlist_id = ?`, position, itemID, playlistID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE playlists SET updated_at = unixepoch() WHERE id = ?`, playlistID)
	return nil
}

func (s *Store) RemovePlaylistItem(ctx context.Context, playlistID, itemID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM playlist_items WHERE id = ? AND playlist_id = ?`, itemID, playlistID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE playlists SET updated_at = unixepoch() WHERE id = ?`, playlistID)
	return nil
}

// EntriesByIDs 按 id 批量取条目（含关联），用于歌单里填充条目摘要。
func (s *Store) EntriesByIDs(ctx context.Context, ids []string) (map[string]Entry, error) {
	out := map[string]Entry{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+entryColumns+` FROM media_entries
		WHERE id IN (`+placeholders+`) AND deleted_at IS NULL`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out[e.ID] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rels, err := s.relationsFor(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, e := range out {
		e.Relations = rels[id]
		out[id] = e
	}
	return out, nil
}

// CountPlaylistOwner 用于权限判断：返回歌单拥有者与是否存在。
func (s *Store) PlaylistOwner(ctx context.Context, id string) (string, error) {
	var owner string
	err := s.db.QueryRowContext(ctx, `SELECT owner_id FROM playlists
		WHERE id = ? AND deleted_at IS NULL`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return owner, err
}

// PlaylistCoverEntryIDs 计算每个歌单的自动封面条目：
// 取歌单里排在最上面（position 最小）的条目，如果它没有封面就往后找第一个有封面的；
// 都没有封面则不出现在结果里。一次查询批量算，避免 N+1。
func (s *Store) PlaylistCoverEntryIDs(ctx context.Context, playlistIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(playlistIDs))
	if len(playlistIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(playlistIDs)), ",")
	args := make([]any, 0, len(playlistIDs))
	for _, id := range playlistIDs {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT pi.playlist_id, pi.entry_id,
		EXISTS(SELECT 1 FROM media_relations r WHERE r.entry_id = pi.entry_id AND r.role = 'cover_large')
		FROM playlist_items pi
		JOIN media_entries e ON e.id = pi.entry_id AND e.deleted_at IS NULL
		WHERE pi.playlist_id IN (`+placeholders+`)
		ORDER BY pi.playlist_id, pi.position ASC, pi.added_at ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	firstAny := map[string]string{}
	for rows.Next() {
		var playlistID, entryID string
		var hasCover bool
		if err := rows.Scan(&playlistID, &entryID, &hasCover); err != nil {
			return nil, err
		}
		if _, ok := firstAny[playlistID]; !ok {
			firstAny[playlistID] = entryID
		}
		if _, ok := out[playlistID]; ok || !hasCover {
			continue
		}
		out[playlistID] = entryID
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// 没有任何条目有封面时，退而返回最上面那个条目（前端会显示占位封面）
	for id, entryID := range firstAny {
		if _, ok := out[id]; !ok {
			out[id] = entryID
		}
	}
	return out, nil
}
