package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// File 对应物理文件表。StoragePath 不对外暴露（相对 MEDIA_ROOT）。
type File struct {
	ID            string  `json:"id"`
	SHA256        string  `json:"sha256"`
	SizeBytes     int64   `json:"size_bytes"`
	MimeType      string  `json:"mime_type"`
	Kind          string  `json:"kind"`
	StoragePath   string  `json:"-"`
	OriginalName  *string `json:"original_name"`
	UploadedBy    *string `json:"uploaded_by"`
	RefCount      int64   `json:"ref_count"`
	DurationMS    *int64  `json:"duration_ms"`
	BitrateKbps   *int64  `json:"bitrate_kbps"`
	Codec         *string `json:"codec"`
	SampleRate    *int64  `json:"sample_rate"`
	BitsPerSample *int64  `json:"bits_per_sample"`
	Channels      *int64  `json:"channels"`
	Width         *int64  `json:"width"`
	Height        *int64  `json:"height"`
	CreatedAt     int64   `json:"created_at"`
}

const fileColumns = `id, sha256, size_bytes, mime_type, kind, storage_path,
	original_name, uploaded_by, ref_count, duration_ms, bitrate_kbps, codec,
	sample_rate, bits_per_sample, channels, width, height, created_at`

func scanFile(sc interface{ Scan(...any) error }) (File, error) {
	var f File
	var original, uploader, codec sql.NullString
	var duration, bitrate, sampleRate, bits, channels, width, height sql.NullInt64
	err := sc.Scan(&f.ID, &f.SHA256, &f.SizeBytes, &f.MimeType, &f.Kind, &f.StoragePath,
		&original, &uploader, &f.RefCount, &duration, &bitrate, &codec,
		&sampleRate, &bits, &channels, &width, &height, &f.CreatedAt)
	if err != nil {
		return f, err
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
	return f, nil
}

// CreateFile 写入物理文件记录（files.sha256 唯一，重复即冲突）。
func (s *Store) CreateFile(ctx context.Context, f File) (File, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO files
		(id, sha256, size_bytes, mime_type, kind, storage_path, original_name,
		 uploaded_by, duration_ms, bitrate_kbps, codec, sample_rate, bits_per_sample,
		 channels, width, height)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.ID, f.SHA256, f.SizeBytes, f.MimeType, f.Kind, f.StoragePath,
		nullStrPtr(f.OriginalName), nullStrPtr(f.UploadedBy), nullIntPtr(f.DurationMS),
		nullIntPtr(f.BitrateKbps), nullStrPtr(f.Codec), nullIntPtr(f.SampleRate),
		nullIntPtr(f.BitsPerSample), nullIntPtr(f.Channels), nullIntPtr(f.Width), nullIntPtr(f.Height))
	if err != nil {
		if isUniqueErr(err) {
			return File{}, ErrConflict
		}
		return File{}, err
	}
	return s.GetFileBySHA(ctx, f.SHA256)
}

func (s *Store) GetFileBySHA(ctx context.Context, sha string) (File, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+fileColumns+` FROM files WHERE sha256 = ?`, sha)
	f, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return f, err
}

func (s *Store) GetFile(ctx context.Context, id string) (File, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+fileColumns+` FROM files WHERE id = ?`, id)
	f, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return f, err
}

// ListFilesByOwner 分页返回某用户上传的物理文件。
func (s *Store) ListFilesByOwner(ctx context.Context, ownerID string, page, size int) ([]File, int64, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM files WHERE uploaded_by = ?`, ownerID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+fileColumns+` FROM files
		WHERE uploaded_by = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		ownerID, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]File, 0, size)
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, f)
	}
	return out, total, rows.Err()
}

// AddUploadUsage 结算配额占用；delta 为负时用于回收，结果不会低于 0。
func (s *Store) AddUploadUsage(ctx context.Context, userID string, delta int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users
		SET upload_used_bytes = MAX(upload_used_bytes + ?, 0)
		WHERE id = ?`, delta, userID)
	return err
}

// ensureSchemaUpgrades 对已存在的老库做增量补丁（新库由 schema.sql 直接建好）。
func (s *Store) ensureSchemaUpgrades(ctx context.Context) error {
	has, err := s.hasColumn(ctx, "files", "uploaded_by")
	if err != nil {
		return err
	}
	if !has {
		if _, err := s.db.ExecContext(ctx,
			`ALTER TABLE files ADD COLUMN uploaded_by TEXT REFERENCES users(id) ON DELETE SET NULL`); err != nil {
			return err
		}
	}
	if _, err = s.db.ExecContext(ctx,
		`CREATE INDEX IF NOT EXISTS ix_files_owner ON files(uploaded_by, created_at)`); err != nil {
		return err
	}

	// v8：歌词编码
	if has, err := s.hasColumn(ctx, "lyrics", "encoding"); err != nil {
		return err
	} else if !has {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE lyrics ADD COLUMN encoding TEXT NOT NULL DEFAULT 'auto'`); err != nil {
			return err
		}
	}

	// v12：条目是否允许下载（由上传者控制）
	if has, err := s.hasColumn(ctx, "users", "password_change_locked"); err != nil {
		return err
	} else if !has {
		if _, err := s.db.ExecContext(ctx,
			`ALTER TABLE users ADD COLUMN password_change_locked INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("添加 password_change_locked 列: %w", err)
		}
	}
	if has, err := s.hasColumn(ctx, "media_entries", "allowed_qualities"); err != nil {
		return err
	} else if !has {
		if _, err := s.db.ExecContext(ctx,
			`ALTER TABLE media_entries ADD COLUMN allowed_qualities TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("添加 allowed_qualities 列: %w", err)
		}
	}
	if has, err := s.hasColumn(ctx, "media_entries", "downloadable"); err != nil {
		return err
	} else if !has {
		if _, err := s.db.ExecContext(ctx,
			`ALTER TABLE media_entries ADD COLUMN downloadable INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}

	// v7：条目之间互相关联（歌曲 ↔ MV）
	for _, col := range []struct{ name, ddl string }{
		{"linked_mv_entry_id", `ALTER TABLE media_entries ADD COLUMN linked_mv_entry_id TEXT REFERENCES media_entries(id) ON DELETE SET NULL`},
		{"linked_audio_entry_id", `ALTER TABLE media_entries ADD COLUMN linked_audio_entry_id TEXT REFERENCES media_entries(id) ON DELETE SET NULL`},
	} {
		has, err := s.hasColumn(ctx, "media_entries", col.name)
		if err != nil {
			return err
		}
		if !has {
			if _, err := s.db.ExecContext(ctx, col.ddl); err != nil {
				return err
			}
		}
	}

	// v14：声音平衡增益
	if has, err := s.hasColumn(ctx, "media_entries", "gain"); err != nil {
		return err
	} else if !has {
		if _, err := s.db.ExecContext(ctx,
			`ALTER TABLE media_entries ADD COLUMN gain REAL NOT NULL DEFAULT 1`); err != nil {
			return err
		}
	}

	// v13：单歌曲多 MV —— 把旧的 linked_mv_entry_id 搬进 entry_mv_links（幂等）
	if err := s.MigrateLegacyMVLinks(ctx); err != nil {
		return fmt.Errorf("迁移 MV 挂载关系: %w", err)
	}
	return nil
}

func (s *Store) hasColumn(ctx context.Context, table, column string) (bool, error) {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func intPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func nullStrPtr(v *string) any {
	if v == nil || *v == "" {
		return nil
	}
	return *v
}

func nullIntPtr(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// ClaimGcJob 原子取一条待执行的 gc_file 任务并标记 running；没有则返回 ErrNotFound。
func (s *Store) ClaimGcJob(ctx context.Context) (Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()

	var j Job
	var fileID sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id, job_type, status, file_id, attempts, max_attempts, created_at
		FROM media_jobs WHERE status = 'queued' AND job_type = 'gc_file'
		ORDER BY created_at ASC LIMIT 1`).Scan(
		&j.ID, &j.JobType, &j.Status, &fileID, &j.Attempts, &j.MaxAttempts, &j.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	j.FileID = strPtr(fileID)

	if _, err := tx.ExecContext(ctx, `UPDATE media_jobs
		SET status = 'running', started_at = unixepoch(), attempts = attempts + 1
		WHERE id = ?`, j.ID); err != nil {
		return Job{}, err
	}
	if err := tx.Commit(); err != nil {
		return Job{}, err
	}
	j.Status = "running"
	j.Attempts++
	return j, nil
}

// FinishJob 标记任务结束。
func (s *Store) FinishJob(ctx context.Context, id, status, lastErr string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media_jobs
		SET status = ?, finished_at = unixepoch(), last_error = ?
		WHERE id = ?`, status, nullStr(lastErr), id)
	return err
}

// DeleteFileIfOrphan 引用计数为 0 时删除文件记录，返回被删除记录的磁盘相对路径。
func (s *Store) DeleteFileIfOrphan(ctx context.Context, id string) (string, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()

	var refCount int
	var storagePath string
	err = tx.QueryRowContext(ctx, `SELECT ref_count, storage_path FROM files WHERE id = ?`, id).
		Scan(&refCount, &storagePath)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, err
	}
	if refCount > 0 {
		// 期间又被引用了，放弃回收
		return "", false, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE id = ? AND ref_count = 0`, id); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return storagePath, true, nil
}

// EnqueueJob 写入一条异步任务。
func (s *Store) EnqueueJob(ctx context.Context, jobType, entryID, fileID string, payload any) error {
	return s.EnqueueJobWithQuality(ctx, jobType, entryID, fileID, "", payload)
}

// EnqueueJobWithQuality 写入一条带目标音质的异步任务（音质档位会显示在管理台的任务队列里）。
func (s *Store) EnqueueJobWithQuality(ctx context.Context, jobType, entryID, fileID, quality string, payload any) error {
	var raw any
	if payload != nil {
		if b, err := json.Marshal(payload); err == nil {
			raw = string(b)
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO media_jobs
		(id, job_type, entry_id, file_id, target_quality, payload_json, status)
		VALUES (?,?,?,?,?,?,'queued')`,
		newID(), jobType, nullStr(entryID), nullStr(fileID), nullStr(quality), raw)
	return err
}

// ClaimJob 按类型领取一条待执行任务并标记 running。
func (s *Store) ClaimJob(ctx context.Context, jobTypes []string) (Job, error) {
	if len(jobTypes) == 0 {
		return Job{}, ErrNotFound
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(jobTypes)), ",")
	args := make([]any, 0, len(jobTypes))
	for _, t := range jobTypes {
		args = append(args, t)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()

	var j Job
	var entryID, fileID, payload sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id, job_type, status, entry_id, file_id, payload_json,
			attempts, max_attempts, created_at
		FROM media_jobs WHERE status = 'queued' AND job_type IN (`+placeholders+`)
		ORDER BY created_at ASC LIMIT 1`, args...).Scan(
		&j.ID, &j.JobType, &j.Status, &entryID, &fileID, &payload,
		&j.Attempts, &j.MaxAttempts, &j.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	j.EntryID = strPtr(entryID)
	j.FileID = strPtr(fileID)

	if _, err := tx.ExecContext(ctx, `UPDATE media_jobs
		SET status = 'running', started_at = unixepoch(), attempts = attempts + 1
		WHERE id = ?`, j.ID); err != nil {
		return Job{}, err
	}
	if err := tx.Commit(); err != nil {
		return Job{}, err
	}
	j.Status = "running"
	j.Attempts++
	return j, nil
}

// JobPayload 取任务 payload 原文。
func (s *Store) JobPayload(ctx context.Context, id string) (string, error) {
	var payload sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT payload_json FROM media_jobs WHERE id = ?`, id).Scan(&payload)
	if err != nil {
		return "", err
	}
	return payload.String, nil
}
