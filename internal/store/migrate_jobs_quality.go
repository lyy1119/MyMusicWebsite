package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// jobsTableDDLv6：任务队列的 target_quality 新增 standard 档（音质阶梯重构后补齐）。
const jobsTableDDLv6 = `CREATE TABLE media_jobs (
    id             TEXT PRIMARY KEY,
    job_type       TEXT NOT NULL CHECK (job_type IN (
                       'probe', 'transcode', 'extract_audio',
                       'extract_cover', 'extract_lyrics',
                       'gc_file', 'rehash')),
    entry_id       TEXT REFERENCES media_entries(id) ON DELETE CASCADE,
    file_id        TEXT REFERENCES files(id)         ON DELETE CASCADE,
    target_quality TEXT CHECK (target_quality IN ('fluent', 'standard', 'hq', 'lossless', 'hires')),
    status         TEXT NOT NULL DEFAULT 'queued'
                   CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'canceled')),
    attempts       INTEGER NOT NULL DEFAULT 0,
    max_attempts   INTEGER NOT NULL DEFAULT 3,
    last_error     TEXT,
    payload_json   TEXT,
    created_at     INTEGER NOT NULL DEFAULT (unixepoch()),
    started_at     INTEGER,
    finished_at    INTEGER
)`

// migrateJobQualityTiers 把旧库的 media_jobs 表升级到 target_quality 允许 standard 的版本。
// SQLite 不能改 CHECK 约束，只能重建表。
func (s *Store) migrateJobQualityTiers(ctx context.Context) error {
	var ddl sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'media_jobs'`).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.Contains(ddl.String, "'standard'") {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = s.db.ExecContext(ctx, `PRAGMA foreign_keys = ON`) }()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `ALTER TABLE media_jobs RENAME TO media_jobs_v6`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, jobsTableDDLv6); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO media_jobs
		(id, job_type, entry_id, file_id, target_quality, status, attempts, max_attempts,
		 last_error, payload_json, created_at, started_at, finished_at)
		SELECT id, job_type, entry_id, file_id, target_quality, status, attempts, max_attempts,
		       last_error, payload_json, created_at, started_at, finished_at
		FROM media_jobs_v6`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE media_jobs_v6`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS ix_jobs_pick ON media_jobs(status, created_at)`); err != nil {
		return err
	}
	return tx.Commit()
}
