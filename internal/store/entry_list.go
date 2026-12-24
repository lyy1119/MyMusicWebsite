package store

import (
	"context"
	"strings"
)

type EntryFilter struct {
	Query      string
	Kind       string
	Visibility string
	OwnerID    string
	Sort       string
	Page       int
	PageSize   int
	// ViewerID / ViewerIsAdmin 用于可见性过滤：非管理员只能看自己的 + shared/global。
	ViewerID      string
	ViewerIsAdmin bool
}

func (s *Store) ListEntries(ctx context.Context, f EntryFilter) ([]Entry, int64, error) {
	where := []string{"deleted_at IS NULL"}
	args := []any{}

	if !f.ViewerIsAdmin {
		where = append(where, "((owner_id = ?) OR visibility IN ('shared','global'))")
		args = append(args, f.ViewerID)
	}
	if f.Query != "" {
		where = append(where, "(title LIKE ? OR artist LIKE ? OR album LIKE ?)")
		like := "%" + f.Query + "%"
		args = append(args, like, like, like)
	}
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Visibility != "" {
		where = append(where, "visibility = ?")
		args = append(args, f.Visibility)
	}
	if f.OwnerID != "" {
		where = append(where, "owner_id = ?")
		args = append(args, f.OwnerID)
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_entries WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderBy := "created_at DESC, id ASC"
	switch f.Sort {
	case "created_at":
		orderBy = "created_at ASC, id ASC"
	case "title", "-title":
		orderBy = "title " + sortDir(f.Sort) + ", id ASC"
	case "play_count", "-play_count":
		// 全站播放次数：所有用户 listen_history.play_count 之和
		orderBy = "(SELECT COALESCE(SUM(h.play_count), 0) FROM listen_history h WHERE h.entry_id = media_entries.id) " +
			sortDir(f.Sort) + ", id ASC"
	case "artist", "-artist":
		orderBy = "COALESCE(NULLIF(TRIM(artist), ''), '') " + sortDir(f.Sort) + ", title COLLATE NOCASE ASC, id ASC"
	case "album", "-album":
		orderBy = "COALESCE(NULLIF(TRIM(album), ''), '') " + sortDir(f.Sort) + ", title COLLATE NOCASE ASC, id ASC"
	}

	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+entryColumns+` FROM media_entries WHERE `+cond+
		` ORDER BY `+orderBy+` LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := make([]Entry, 0, size)
	ids := make([]string, 0, size)
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, 0, err
		}
		entries = append(entries, e)
		ids = append(ids, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	rels, err := s.relationsFor(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range entries {
		entries[i].Relations = rels[entries[i].ID]
	}
	songIDs := make([]string, 0, len(entries))
	for i := range entries {
		if entries[i].Kind == "song" {
			songIDs = append(songIDs, entries[i].ID)
		}
	}
	if len(songIDs) > 0 {
		mvs, err := s.linkedMVsFor(ctx, songIDs)
		if err != nil {
			return nil, 0, err
		}
		for i := range entries {
			if entries[i].Kind == "song" {
				entries[i].LinkedMVs = mvs[entries[i].ID]
			}
		}
	}
	// 播放次数取「全站」值：所有用户 listen_history.play_count 之和
	if counts, err := s.playCountsFor(ctx, ids); err == nil {
		for i := range entries {
			entries[i].PlayCount = counts[entries[i].ID]
		}
	}
	return entries, total, nil
}

func sortDir(sort string) string {
	if strings.HasPrefix(sort, "-") {
		return "DESC"
	}
	return "ASC"
}

// relationsFor 一次性取回多个条目的关联（含文件信息），避免 N+1。
