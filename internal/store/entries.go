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
	ID        string  `json:"id"`
	Role      string  `json:"role"`
	Quality   *string `json:"quality"`
	IsPrimary bool    `json:"is_primary"`
	Source    string  `json:"source"`
	// OriginalQuality 上传的原始文件被标记为「原声」（码率没落在任何档位区间时的相邻更低档）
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
	// OriginalQuality 标记该关联的文件是「原声」（码率不在任何档位区间时用）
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
			(id, entry_id, file_id, role, quality, is_primary, source)
			VALUES (?,?,?,?,?,?,?)`,
			newID(), e.ID, rel.FileID, rel.Role, nullStr(rel.Quality),
			boolToInt(rel.IsPrimary), rel.Source); err != nil {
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
		r.source, r.original_quality, r.created_at, `+qualifiedFileColumns("f")+`
		FROM media_relations r JOIN files f ON f.id = r.file_id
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
		if err := rows.Scan(&rel.ID, &entryID, &rel.Role, &quality, &isPrimary, &rel.Source, &originalQuality, &rel.CreatedAt,
			&f.ID, &f.SHA256, &f.SizeBytes, &f.MimeType, &f.Kind, &f.StoragePath,
			&original, &uploader, &f.RefCount, &duration, &bitrate, &codec,
			&sampleRate, &bits, &channels, &width, &height, &f.CreatedAt); err != nil {
			return nil, err
		}
		rel.Quality = strPtr(quality)
		rel.IsPrimary = isPrimary == 1
		rel.OriginalQuality = originalQuality != 0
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

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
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

// DeleteTranscodedAudioRelations 删除某条目所有「转码生成」的音频关联（原始文件不动）。
// 用于手工「重新转码」：先清掉旧产物再按新阶梯重新生成。
func (s *Store) DeleteTranscodedAudioRelations(ctx context.Context, entryID string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM media_relations WHERE entry_id = ? AND role = 'audio' AND source = 'transcoded'`, entryID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateRelationQuality 更新某条音频关联的档位与「原声」标记（重新推断音质用）。
func (s *Store) UpdateRelationQuality(ctx context.Context, relationID, quality string, original bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE media_relations SET quality = ?, original_quality = ? WHERE id = ?`,
		nullStr(quality), boolToInt(original), relationID)
	if err != nil && isUniqueErr(err) {
		return ErrConflict
	}
	return err
}

// ReplaceSourceRelation 把条目的「源」关联换成新的文件：旧源关联删除、新文件以
// source='replaced' 重新插入（is_primary=1，保持 primary 唯一索引），
// 并删除基于旧源生成的派生转码关联（audio 的 source='transcoded' / 视频三档网页版）。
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

	// 删除基于旧源的派生转码产物（它们的引用计数由触发器自动递减，GC 会清理文件）
	if role == "audio" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_relations
			WHERE entry_id = ? AND role = 'audio' AND source = 'transcoded'`, entryID); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_relations
			WHERE entry_id = ? AND role IN ('video_web', 'video_web_720', 'video_web_low')`, entryID); err != nil {
			return err
		}
	}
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
