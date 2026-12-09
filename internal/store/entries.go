package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Entry 对应 media_entries（Readme 里的 Songs 逻辑实体）。
type Entry struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Title       string     `json:"title"`
	Artist      *string    `json:"artist"`
	Album       *string    `json:"album"`
	TrackNo     *int64     `json:"track_no"`
	ReleaseYear *int64     `json:"release_year"`
	Genre       *string    `json:"genre"`
	Description *string    `json:"description"`
	AdminNote   *string    `json:"admin_note"`
	OwnerID     string     `json:"owner_id"`
	Visibility  string     `json:"visibility"`
	Status      string     `json:"status"`
	PlayCount   int64      `json:"play_count"`
	CreatedAt   int64      `json:"created_at"`
	UpdatedAt   int64      `json:"updated_at"`
	DeletedAt   *int64     `json:"deleted_at,omitempty"`
	Relations   []Relation `json:"relations,omitempty"`
}

// Relation 是实体与物理文件的关联，附带文件信息便于前端直接展示。
type Relation struct {
	ID        string  `json:"id"`
	Role      string  `json:"role"`
	Quality   *string `json:"quality"`
	IsPrimary bool    `json:"is_primary"`
	Source    string  `json:"source"`
	CreatedAt int64   `json:"created_at"`
	File      File    `json:"file"`
}

// NewRelation 是创建条目时提交的关联描述。
type NewRelation struct {
	FileID    string
	Role      string
	Quality   string
	IsPrimary bool
	Source    string
}

const entryColumns = `id, kind, title, artist, album, track_no, release_year, genre,
	description, admin_note, owner_id, visibility, status, play_count,
	created_at, updated_at, deleted_at`

func scanEntry(sc interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	var artist, album, genre, desc, note sql.NullString
	var trackNo, year, deleted sql.NullInt64
	err := sc.Scan(&e.ID, &e.Kind, &e.Title, &artist, &album, &trackNo, &year, &genre,
		&desc, &note, &e.OwnerID, &e.Visibility, &e.Status, &e.PlayCount,
		&e.CreatedAt, &e.UpdatedAt, &deleted)
	if err != nil {
		return e, err
	}
	e.Artist = strPtr(artist)
	e.Album = strPtr(album)
	e.Genre = strPtr(genre)
	e.Description = strPtr(desc)
	e.AdminNote = strPtr(note)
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
		 admin_note, owner_id, visibility, status)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.Kind, e.Title, nullStrPtr(e.Artist), nullStrPtr(e.Album),
		nullIntPtr(e.TrackNo), nullIntPtr(e.ReleaseYear), nullStrPtr(e.Genre),
		nullStrPtr(e.Description), nullStrPtr(e.AdminNote),
		e.OwnerID, e.Visibility, e.Status); err != nil {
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
		orderBy = "play_count " + sortDir(f.Sort) + ", id ASC"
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
		r.source, r.created_at, `+qualifiedFileColumns("f")+`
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

		if err := rows.Scan(&rel.ID, &entryID, &rel.Role, &quality, &isPrimary, &rel.Source, &rel.CreatedAt,
			&f.ID, &f.SHA256, &f.SizeBytes, &f.MimeType, &f.Kind, &f.StoragePath,
			&original, &uploader, &f.RefCount, &duration, &bitrate, &codec,
			&sampleRate, &bits, &channels, &width, &height, &f.CreatedAt); err != nil {
			return nil, err
		}
		rel.Quality = strPtr(quality)
		rel.IsPrimary = isPrimary == 1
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
	OwnerID     *string
	Title       *string
	Artist      *string
	Album       *string
	Genre       *string
	Description *string
	AdminNote   *string
	Visibility  *string
	TrackNo     *int64
	ReleaseYear *int64
}

func (s *Store) UpdateEntry(ctx context.Context, id string, p EntryPatch) (Entry, error) {
	sets := []string{"updated_at = unixepoch()"}
	args := []any{}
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
		(id, entry_id, file_id, role, quality, is_primary, source)
		VALUES (?,?,?,?,?,?,?)`,
		newID(), entryID, rel.FileID, rel.Role, nullStr(rel.Quality), boolToInt(rel.IsPrimary), rel.Source)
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
