package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Lyric 是歌词库里的一条记录，歌词内容本体在 files 表（按 sha256 去重）。
type Lyric struct {
	ID         string `json:"id"`
	OwnerID    string `json:"owner_id"`
	FileID     string `json:"file_id"`
	Name       string `json:"name"`
	Visibility string `json:"visibility"` // private | public
	Encoding   string `json:"encoding"`   // auto | utf-8 | gb18030 | big5 | utf-16le | utf-16be
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	// 冗余展示字段
	SizeBytes    int64   `json:"size_bytes"`
	OriginalName *string `json:"original_name"`
	UsedBy       int64   `json:"used_by"`
}

const lyricColumns = `l.id, l.owner_id, l.file_id, l.name, l.visibility, l.encoding,
	l.created_at, l.updated_at, f.size_bytes, f.original_name`

func scanLyric(sc interface{ Scan(...any) error }) (Lyric, error) {
	var l Lyric
	var original sql.NullString
	err := sc.Scan(&l.ID, &l.OwnerID, &l.FileID, &l.Name, &l.Visibility, &l.Encoding,
		&l.CreatedAt, &l.UpdatedAt, &l.SizeBytes, &original)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	l.OriginalName = strPtr(original)
	return l, err
}

// CreateLyric 登记一个歌词文件；同一用户重复登记同一文件视为同一条。
func (s *Store) CreateLyric(ctx context.Context, l Lyric) (Lyric, error) {
	if l.Encoding == "" {
		l.Encoding = "auto"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO lyrics(id, owner_id, file_id, name, visibility, encoding)
		VALUES (?,?,?,?,?,?)`, l.ID, l.OwnerID, l.FileID, l.Name, l.Visibility, l.Encoding)
	if err != nil {
		if isUniqueErr(err) {
			// 已登记过：直接返回已有记录
			return s.GetLyricByFile(ctx, l.OwnerID, l.FileID)
		}
		return Lyric{}, err
	}
	return s.GetLyric(ctx, l.ID)
}

func (s *Store) GetLyric(ctx context.Context, id string) (Lyric, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+lyricColumns+` FROM lyrics l
		JOIN files f ON f.id = l.file_id WHERE l.id = ?`, id)
	return scanLyric(row)
}

func (s *Store) GetLyricByFile(ctx context.Context, ownerID, fileID string) (Lyric, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+lyricColumns+` FROM lyrics l
		JOIN files f ON f.id = l.file_id WHERE l.owner_id = ? AND l.file_id = ?`, ownerID, fileID)
	return scanLyric(row)
}

type LyricFilter struct {
	Query         string
	Mine          bool // 只看自己的
	Page          int
	PageSize      int
	ViewerID      string
	ViewerIsAdmin bool
}

// ListLyrics 返回「自己的 + 公开的」歌词库。
func (s *Store) ListLyrics(ctx context.Context, f LyricFilter) ([]Lyric, int64, error) {
	where := []string{"1=1"}
	args := []any{}

	if f.Mine {
		where = append(where, "l.owner_id = ?")
		args = append(args, f.ViewerID)
	} else if !f.ViewerIsAdmin {
		where = append(where, "(l.owner_id = ? OR l.visibility = 'public')")
		args = append(args, f.ViewerID)
	}
	if f.Query != "" {
		where = append(where, "l.name LIKE ?")
		args = append(args, "%"+f.Query+"%")
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lyrics l WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	rows, err := s.db.QueryContext(ctx, `SELECT `+lyricColumns+`,
			(SELECT COUNT(*) FROM media_relations r WHERE r.file_id = l.file_id AND r.role = 'lyrics') AS used_by
		FROM lyrics l JOIN files f ON f.id = l.file_id
		WHERE `+cond+` ORDER BY l.created_at DESC LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Lyric, 0, size)
	for rows.Next() {
		var l Lyric
		var original sql.NullString
		if err := rows.Scan(&l.ID, &l.OwnerID, &l.FileID, &l.Name, &l.Visibility, &l.Encoding,
			&l.CreatedAt, &l.UpdatedAt, &l.SizeBytes, &original, &l.UsedBy); err != nil {
			return nil, 0, err
		}
		l.OriginalName = strPtr(original)
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func (s *Store) UpdateLyric(ctx context.Context, id string, name, visibility, encoding *string) (Lyric, error) {
	sets := []string{"updated_at = unixepoch()"}
	args := []any{}
	if name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *name)
	}
	if visibility != nil {
		sets = append(sets, "visibility = ?")
		args = append(args, *visibility)
	}
	if encoding != nil {
		sets = append(sets, "encoding = ?")
		args = append(args, *encoding)
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE lyrics SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return Lyric{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Lyric{}, ErrNotFound
	}
	return s.GetLyric(ctx, id)
}

// DeleteLyric 只删登记记录，不动物理文件（可能还被别的条目引用）。
func (s *Store) DeleteLyric(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM lyrics WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// EntryOfLyrics 返回某个条目当前关联的歌词（通过 media_relations 的 lyrics 关联）。
func (s *Store) LyricOfEntry(ctx context.Context, entryID string) (*Lyric, error) {
	var lyricID string
	err := s.db.QueryRowContext(ctx, `SELECT l.id FROM lyrics l
		JOIN media_relations r ON r.file_id = l.file_id AND r.role = 'lyrics'
		WHERE r.entry_id = ? LIMIT 1`, entryID).Scan(&lyricID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	l, err := s.GetLyric(ctx, lyricID)
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// DetachLyricsFile 把指向某个歌词文件的所有关联摘掉（删除歌词库记录时用），
// 触发引用计数递减，文件若无人引用会进回收站。
func (s *Store) DetachLyricsFile(ctx context.Context, fileID string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM media_relations WHERE file_id = ? AND role = 'lyrics'`, fileID)
	return err
}
