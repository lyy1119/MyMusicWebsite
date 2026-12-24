package store

import (
	"context"
)

// EntriesNeedingWebVideo 找出「有 MV 但还没有浏览器通用版本」的条目，供转码补齐。
func (s *Store) EntriesNeedingWebVideo(ctx context.Context) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+entryColumns+` FROM media_entries e
		WHERE e.deleted_at IS NULL AND e.kind = 'mv'
		  AND EXISTS (SELECT 1 FROM media_relations r WHERE r.entry_id = e.id AND r.role = 'video')
		  AND NOT EXISTS (SELECT 1 FROM media_relations r2 WHERE r2.entry_id = e.id AND r2.role = 'video_web')
		ORDER BY e.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EntriesNeedingWebAudio 找出「无损/Hi-Res 但还没有 AAC 兜底版本」的歌曲条目。
func (s *Store) EntriesNeedingWebAudio(ctx context.Context) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+entryColumns+` FROM media_entries e
		WHERE e.deleted_at IS NULL AND e.kind = 'song'
		  AND EXISTS (SELECT 1 FROM media_relations r WHERE r.entry_id = e.id AND r.role = 'audio'
		              AND r.quality IN ('lossless','hires') AND r.source <> 'transcoded')
		  AND NOT EXISTS (SELECT 1 FROM media_relations r2 WHERE r2.entry_id = e.id AND r2.role = 'audio'
		              AND r2.source = 'transcoded')
		ORDER BY e.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EntriesNeedingCover 找出「有视频但没有封面」的条目，用于批量补首帧封面。
func (s *Store) EntriesNeedingCover(ctx context.Context) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+entryColumns+` FROM media_entries e
		WHERE e.deleted_at IS NULL
		  AND EXISTS (SELECT 1 FROM media_relations r WHERE r.entry_id = e.id AND r.role = 'video')
		  AND NOT EXISTS (SELECT 1 FROM media_relations r2 WHERE r2.entry_id = e.id AND r2.role = 'cover_large')
		ORDER BY e.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EntriesHavingRole 返回所有含指定角色关联的条目（force 重转时用）。
func (s *Store) EntriesHavingRole(ctx context.Context, role string) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+entryColumns+` FROM media_entries e
		WHERE e.deleted_at IS NULL
		  AND EXISTS (SELECT 1 FROM media_relations r WHERE r.entry_id = e.id AND r.role = ?)
		ORDER BY e.created_at ASC`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
