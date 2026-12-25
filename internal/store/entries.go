package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Entry 对应 media_entries（Readme 里的 Songs 逻辑实体）。
type Entry struct {
	ID                 string  `json:"id"`
	Kind               string  `json:"kind"`
	Title              string  `json:"title"`
	Artist             *string `json:"artist"`
	Album              *string `json:"album"`
	TrackNo            *int64  `json:"track_no"`
	ReleaseYear        *int64  `json:"release_year"`
	Genre              *string `json:"genre"`
	Description        *string `json:"description"`
	AdminNote          *string `json:"admin_note"`
	LinkedMVEntryID    *string `json:"linked_mv_entry_id"`
	LinkedAudioEntryID *string `json:"linked_audio_entry_id"`
	OwnerID            string  `json:"owner_id"`
	Visibility         string  `json:"visibility"`
	// Downloadable 是否允许他人下载各码率文件（由上传者/管理员控制）
	Downloadable bool `json:"downloadable"`
	// AllowedQualities 允许播放的画质白名单（按 kind 分组，JSON）：
	// {"audio":["hq","fluent"],"video":["medium"]}
	// 为空串表示未做限制（全部允许）；某个 kind 存在但数组为空表示该类型禁止播放。
	AllowedQualities string `json:"allowed_qualities_raw,omitempty"`
	Status           string `json:"status"`
	PlayCount        int64  `json:"play_count"`
	// Gain 声音平衡增益（线性振幅，1 表示不调整）
	Gain      float64    `json:"gain"`
	CreatedAt int64      `json:"created_at"`
	UpdatedAt int64      `json:"updated_at"`
	DeletedAt *int64     `json:"deleted_at,omitempty"`
	Relations []Relation `json:"relations,omitempty"`
	// LinkedMVs 该歌曲挂载的 MV 列表（来自 entry_mv_links）
	LinkedMVs []LinkedMV `json:"linked_mvs,omitempty"`
}

// LinkedMV 是挂载到歌曲上的 MV 摘要。
type LinkedMV struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Artist     *string `json:"artist"`
	DurationMS *int64  `json:"duration_ms"`
	HasCover   bool    `json:"has_cover"`
	// MaxVideoHeight 视频最高分辨率（API 用它换算成 1080p/720p 之类标签）
	MaxVideoHeight int64 `json:"max_video_height"`
}

// Relation 是实体与物理文件的关联，附带文件信息便于前端直接展示。
type Relation struct {
	StreamID  string  `json:"-"`
	ID        string  `json:"id"`
	Role      string  `json:"role"`
	Quality   *string `json:"quality"`
	IsPrimary bool    `json:"is_primary"`
	Source    string  `json:"source"`
	// OriginalQuality 上传的原始文件被标记为「原声」（仅下载）
	OriginalQuality bool  `json:"original_quality"`
	CreatedAt       int64 `json:"created_at"`
	File            File  `json:"file"`
}

// NewRelation 是创建条目时提交的关联描述。
type NewRelation struct {
	FileID    string
	Role      string
	Quality   string
	IsPrimary bool
	Source    string
	// OriginalQuality 标记该关联的文件是「原声」（仅下载）
	OriginalQuality bool
}

const entryColumns = `id, kind, title, artist, album, track_no, release_year, genre,
	description, admin_note, linked_mv_entry_id, linked_audio_entry_id,
	owner_id, visibility, downloadable, allowed_qualities, status, play_count, gain, created_at, updated_at, deleted_at`

func scanEntry(sc interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	var artist, album, genre, desc, note, linkedMV, linkedAudio sql.NullString
	var trackNo, year, deleted sql.NullInt64
	var allowed sql.NullString
	err := sc.Scan(&e.ID, &e.Kind, &e.Title, &artist, &album, &trackNo, &year, &genre,
		&desc, &note, &linkedMV, &linkedAudio, &e.OwnerID, &e.Visibility, &e.Downloadable,
		&allowed, &e.Status, &e.PlayCount, &e.Gain, &e.CreatedAt, &e.UpdatedAt, &deleted)
	e.AllowedQualities = allowed.String
	if err != nil {
		return e, err
	}
	e.Artist = strPtr(artist)
	e.Album = strPtr(album)
	e.Genre = strPtr(genre)
	e.Description = strPtr(desc)
	e.AdminNote = strPtr(note)
	e.LinkedMVEntryID = strPtr(linkedMV)
	e.LinkedAudioEntryID = strPtr(linkedAudio)
	e.TrackNo = intPtr(trackNo)
	e.ReleaseYear = intPtr(year)
	e.DeletedAt = intPtr(deleted)
	return e, nil
}

// CreateEntry 在一个事务里写入条目与全部关联；关联插入会触发 files.ref_count 自增。
func (s *Store) CreateEntry(ctx context.Context, e Entry, rels []NewRelation) (Entry, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT INTO media_entries
		(id, kind, title, artist, album, track_no, release_year, genre, description,
		 admin_note, linked_mv_entry_id, linked_audio_entry_id, owner_id, visibility,
		 downloadable, allowed_qualities, status)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.Kind, e.Title, nullStrPtr(e.Artist), nullStrPtr(e.Album),
		nullIntPtr(e.TrackNo), nullIntPtr(e.ReleaseYear), nullStrPtr(e.Genre),
		nullStrPtr(e.Description), nullStrPtr(e.AdminNote),
		nullStrPtr(e.LinkedMVEntryID), nullStrPtr(e.LinkedAudioEntryID),
		e.OwnerID, e.Visibility, boolToInt(e.Downloadable), e.AllowedQualities, e.Status); err != nil {
		if isUniqueErr(err) {
			return Entry{}, ErrConflict
		}
		return Entry{}, err
	}

	for _, rel := range rels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_relations
			(id, entry_id, file_id, role, quality, is_primary, source, original_quality)
			VALUES (?,?,?,?,?,?,?,?)`,
			newID(), e.ID, rel.FileID, rel.Role, nullStr(rel.Quality),
			boolToInt(rel.IsPrimary), rel.Source, boolToInt(rel.OriginalQuality)); err != nil {
			return Entry{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Entry{}, err
	}
	return s.GetEntry(ctx, e.ID)
}

func (s *Store) GetEntry(ctx context.Context, id string) (Entry, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM media_entries WHERE id = ?`, id)
	e, err := scanEntry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	rels, err := s.relationsFor(ctx, []string{e.ID})
	if err != nil {
		return Entry{}, err
	}
	e.Relations = rels[e.ID]
	if e.Kind == "song" {
		mvs, err := s.linkedMVsFor(ctx, []string{e.ID})
		if err != nil {
			return Entry{}, err
		}
		e.LinkedMVs = mvs[e.ID]
	}
	if counts, err := s.playCountsFor(ctx, []string{e.ID}); err == nil {
		e.PlayCount = counts[e.ID]
	}
	return e, nil
}

type EntryPatch struct {
	LinkedMVEntryID    *string
	LinkedAudioEntryID *string
	OwnerID            *string
	Title              *string
	Artist             *string
	Album              *string
	Genre              *string
	Description        *string
	AdminNote          *string
	Visibility         *string
	Downloadable       *bool
	// AllowedQualities 画质白名单 JSON；nil 表示不修改
	AllowedQualities *string
	TrackNo          *int64
	ReleaseYear      *int64
}

func (s *Store) UpdateEntry(ctx context.Context, id string, p EntryPatch) (Entry, error) {
	sets := []string{"updated_at = unixepoch()"}
	args := []any{}
	if p.LinkedMVEntryID != nil {
		sets = append(sets, "linked_mv_entry_id = ?")
		args = append(args, nullStr(*p.LinkedMVEntryID))
	}
	if p.LinkedAudioEntryID != nil {
		sets = append(sets, "linked_audio_entry_id = ?")
		args = append(args, nullStr(*p.LinkedAudioEntryID))
	}
	if p.OwnerID != nil {
		sets = append(sets, "owner_id = ?")
		args = append(args, *p.OwnerID)
	}
	if p.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *p.Title)
	}
	if p.Artist != nil {
		sets = append(sets, "artist = ?")
		args = append(args, nullStr(*p.Artist))
	}
	if p.Album != nil {
		sets = append(sets, "album = ?")
		args = append(args, nullStr(*p.Album))
	}
	if p.Genre != nil {
		sets = append(sets, "genre = ?")
		args = append(args, nullStr(*p.Genre))
	}
	if p.Description != nil {
		sets = append(sets, "description = ?")
		args = append(args, nullStr(*p.Description))
	}
	if p.AdminNote != nil {
		sets = append(sets, "admin_note = ?")
		args = append(args, nullStr(*p.AdminNote))
	}
	if p.Visibility != nil {
		sets = append(sets, "visibility = ?")
		args = append(args, *p.Visibility)
	}
	if p.AllowedQualities != nil {
		sets = append(sets, "allowed_qualities = ?")
		args = append(args, *p.AllowedQualities)
	}
	if p.Downloadable != nil {
		sets = append(sets, "downloadable = ?")
		args = append(args, boolToInt(*p.Downloadable))
	}
	if p.TrackNo != nil {
		sets = append(sets, "track_no = ?")
		args = append(args, nullIntPtr(p.TrackNo))
	}
	if p.ReleaseYear != nil {
		sets = append(sets, "release_year = ?")
		args = append(args, nullIntPtr(p.ReleaseYear))
	}
	args = append(args, id)

	res, err := s.db.ExecContext(ctx, `UPDATE media_entries SET `+strings.Join(sets, ", ")+
		` WHERE id = ? AND deleted_at IS NULL`, args...)
	if err != nil {
		return Entry{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Entry{}, ErrNotFound
	}
	return s.GetEntry(ctx, id)
}

// DeleteEntry 解除全部关联（触发 ref_count 递减、供 GC 回收）并软删除条目。
func (s *Store) DeleteEntry(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM media_relations WHERE entry_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE media_entries
		SET deleted_at = unixepoch(), status = 'deleted', updated_at = unixepoch()
		WHERE id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpdateEntryGain 更新条目的声音平衡增益（线性振幅）。
func (s *Store) UpdateEntryGain(ctx context.Context, id string, gain float64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media_entries SET gain = ?, updated_at = unixepoch() WHERE id = ?`, gain, id)
	if err != nil && isUniqueErr(err) {
		return ErrConflict
	}
	return err
}

// playCountsFor 返回每个条目的「全站」播放次数（所有用户 listen_history.play_count 之和）。
func (s *Store) playCountsFor(ctx context.Context, entryIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(entryIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(entryIDs)), ",")
	args := make([]any, 0, len(entryIDs))
	for _, id := range entryIDs {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT entry_id, COALESCE(SUM(play_count), 0)
		FROM listen_history WHERE entry_id IN (`+placeholders+`) GROUP BY entry_id`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var entryID string
		var count int64
		if err := rows.Scan(&entryID, &count); err != nil {
			return out, err
		}
		out[entryID] = count
	}
	return out, rows.Err()
}
