package store

import (
	"context"
	"testing"
)

// TestMigrateJobQualityTiers 验证旧库 media_jobs（target_quality 不含 standard）迁移后可以写入 standard，
// 且旧任务数据保留。
func TestMigrateJobQualityTiers(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	if _, err := st.db.ExecContext(ctx, `DROP TABLE media_jobs`); err != nil {
		t.Fatalf("drop: %v", err)
	}
	oldDDL := `CREATE TABLE media_jobs (
		id             TEXT PRIMARY KEY,
		job_type       TEXT NOT NULL CHECK (job_type IN ('probe','transcode','extract_audio','extract_cover','extract_lyrics','gc_file','rehash')),
		entry_id       TEXT REFERENCES media_entries(id) ON DELETE CASCADE,
		file_id        TEXT REFERENCES files(id)         ON DELETE CASCADE,
		target_quality TEXT CHECK (target_quality IN ('fluent', 'hq', 'lossless', 'hires')),
		status         TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','succeeded','failed','canceled')),
		attempts       INTEGER NOT NULL DEFAULT 0,
		max_attempts   INTEGER NOT NULL DEFAULT 3,
		last_error     TEXT,
		payload_json   TEXT,
		created_at     INTEGER NOT NULL DEFAULT (unixepoch()),
		started_at     INTEGER,
		finished_at    INTEGER
	)`
	if _, err := st.db.ExecContext(ctx, oldDDL); err != nil {
		t.Fatalf("old table: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO media_jobs(id, job_type, target_quality, status) VALUES ('j-old','transcode','hq','queued')`); err != nil {
		t.Fatalf("insert old row: %v", err)
	}

	if err := st.migrateJobQualityTiers(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// 迁移后可以写入 standard
	if _, err := st.db.ExecContext(ctx, `INSERT INTO media_jobs(id, job_type, target_quality, status) VALUES ('j-std','transcode','standard','queued')`); err != nil {
		t.Fatalf("insert standard: %v", err)
	}
	// 旧数据还在
	var count int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_jobs WHERE id = 'j-old' AND target_quality = 'hq'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("旧任务应保留: count=%d err=%v", count, err)
	}
	// 幂等
	if err := st.migrateJobQualityTiers(ctx); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
}
