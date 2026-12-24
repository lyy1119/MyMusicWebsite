package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type Job struct {
	ID            string  `json:"id"`
	JobType       string  `json:"job_type"`
	Status        string  `json:"status"`
	EntryID       *string `json:"entry_id"`
	FileID        *string `json:"file_id"`
	TargetQuality *string `json:"target_quality"`
	Attempts      int64   `json:"attempts"`
	MaxAttempts   int64   `json:"max_attempts"`
	LastError     *string `json:"last_error"`
	// Payload 任务参数原文（JSON），管理台用来展示目标对象/变体
	Payload    *string `json:"payload,omitempty"`
	Progress   int64   `json:"progress"`
	CreatedAt  int64   `json:"created_at"`
	StartedAt  *int64  `json:"started_at"`
	FinishedAt *int64  `json:"finished_at"`
}

type JobFilter struct {
	Status   string
	JobType  string
	Page     int
	PageSize int
}

func (s *Store) ListJobs(ctx context.Context, f JobFilter) ([]Job, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	if f.JobType != "" {
		where = append(where, "job_type = ?")
		args = append(args, f.JobType)
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_jobs WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, job_type, status, entry_id, file_id, target_quality,
		attempts, max_attempts, last_error, payload_json, created_at, started_at, finished_at
		FROM media_jobs WHERE `+cond+` ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Job, 0, size)
	for rows.Next() {
		var j Job
		var entryID, fileID, quality, lastErr, payload sql.NullString
		var started, finished sql.NullInt64
		if err := rows.Scan(&j.ID, &j.JobType, &j.Status, &entryID, &fileID, &quality,
			&j.Attempts, &j.MaxAttempts, &lastErr, &payload, &j.CreatedAt, &started, &finished); err != nil {
			return nil, 0, err
		}
		j.EntryID = strPtr(entryID)
		j.FileID = strPtr(fileID)
		j.TargetQuality = strPtr(quality)
		j.LastError = strPtr(lastErr)
		j.Payload = strPtr(payload)
		if started.Valid {
			v := started.Int64
			j.StartedAt = &v
		}
		if finished.Valid {
			v := finished.Int64
			j.FinishedAt = &v
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

// EnqueueGCOrphans 把「无人引用且已过保留期」的文件排进 GC 队列，返回入队数量。
func (s *Store) EnqueueGCOrphans(ctx context.Context, retentionHours int) (int64, error) {
	// 两类都算孤儿：
	//   1) 曾经被引用、后来引用计数归零（orphaned_at 已写入）
	//   2) 生成了但从未被引用（如转码产物在条目删除后才入库），用 created_at 兜底判定
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM files
		WHERE ref_count = 0
		  AND COALESCE(orphaned_at, created_at) <= unixepoch() - ?
		  AND NOT EXISTS (
		    SELECT 1 FROM media_jobs j
		    WHERE j.file_id = files.id AND j.job_type = 'gc_file'
		      AND j.status IN ('queued', 'running')
		  )`, retentionHours*3600)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) == 0 {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var queued int64
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_jobs(id, job_type, file_id, status)
			VALUES(?, 'gc_file', ?, 'queued')`, newID(), id); err != nil {
			return 0, err
		}
		queued++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return queued, nil
}

// RequeueRunningJobs 启动时把上次进程遗留的 running 任务重新排队：
// 进程崩溃/被强制重启时正在跑的任务不会自己结束，状态会永远停在 running。
func (s *Store) RequeueRunningJobs(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE media_jobs
		SET status = 'queued', started_at = NULL
		WHERE status = 'running'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteJobs 删除任务队列里的若干任务（按 id）。
// includeRunning=false 时运行中的任务不删（worker 还在用）；不存在的 id 也跳过，
// 返回实际删除数与未删除的 id 列表。
func (s *Store) DeleteJobs(ctx context.Context, ids []string, includeRunning bool) (int, []string, error) {
	deleted := 0
	skipped := make([]string, 0)
	for _, id := range ids {
		if id == "" {
			continue
		}
		var status string
		err := s.db.QueryRowContext(ctx, `SELECT status FROM media_jobs WHERE id = ?`, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			skipped = append(skipped, id)
			continue
		}
		if err != nil {
			return deleted, skipped, err
		}
		if status == "running" && !includeRunning {
			skipped = append(skipped, id)
			continue
		}
		res, err := s.db.ExecContext(ctx, `DELETE FROM media_jobs WHERE id = ?`, id)
		if err != nil {
			return deleted, skipped, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted++
		} else {
			skipped = append(skipped, id)
		}
	}
	return deleted, skipped, nil
}

// DeleteAllJobs 清空任务队列；includeRunning=false 时保留运行中的任务。
// 注意：正在执行的 ffmpeg 不会被中断，只是任务记录被删。
func (s *Store) DeleteAllJobs(ctx context.Context, includeRunning bool) (int64, error) {
	query := `DELETE FROM media_jobs WHERE status <> 'running'`
	if includeRunning {
		query = `DELETE FROM media_jobs`
	}
	res, err := s.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteFinishedJobs 一键清除已完成（succeeded）和失败（failed）的任务；
// includeRunning 时连运行中的任务一起清除。
func (s *Store) DeleteFinishedJobs(ctx context.Context, includeRunning bool) (int64, error) {
	query := `DELETE FROM media_jobs WHERE status IN ('succeeded', 'failed')`
	if includeRunning {
		query = `DELETE FROM media_jobs WHERE status IN ('succeeded', 'failed', 'running')`
	}
	res, err := s.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
