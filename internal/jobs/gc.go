// Package jobs 负责异步任务的执行。目前只有垃圾回收（gc_file），
// 转码在条目创建时直接异步完成。
package jobs

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// GCWorker 定期清理「引用计数归零且已过保留期」的物理文件。
type GCWorker struct {
	store     *store.Store
	mediaRoot string
	log       *slog.Logger
	interval  time.Duration
}

func NewGCWorker(st *store.Store, mediaRoot string, log *slog.Logger) *GCWorker {
	return &GCWorker{store: st, mediaRoot: mediaRoot, log: log, interval: 30 * time.Second}
}

// Run 常驻循环，ctx 取消时退出。
func (w *GCWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.drain(ctx)
		}
	}
}

// Drain 立即处理一轮（供手动触发后调用）。
func (w *GCWorker) Drain(ctx context.Context) { w.drain(ctx) }

func (w *GCWorker) drain(ctx context.Context) {
	for {
		job, err := w.store.ClaimGcJob(ctx)
		if errors.Is(err, store.ErrNotFound) {
			return
		}
		if err != nil {
			w.log.Warn("领取回收任务失败", "err", err)
			return
		}
		w.processOne(ctx, job)
	}
}

func (w *GCWorker) processOne(ctx context.Context, job store.Job) {
	if job.FileID == nil {
		_ = w.store.FinishJob(ctx, job.ID, "failed", "任务缺少 file_id")
		return
	}
	relPath, deleted, err := w.store.DeleteFileIfOrphan(ctx, *job.FileID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			_ = w.store.FinishJob(ctx, job.ID, "succeeded", "文件记录已不存在")
			return
		}
		_ = w.store.FinishJob(ctx, job.ID, "failed", err.Error())
		w.log.Warn("回收文件失败", "file", *job.FileID, "err", err)
		return
	}
	if !deleted {
		_ = w.store.FinishJob(ctx, job.ID, "canceled", "文件又被引用，跳过回收")
		w.log.Info("文件已被重新引用，跳过回收", "file", *job.FileID)
		return
	}

	abs := filepath.Join(w.mediaRoot, filepath.Clean("/"+relPath))
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		w.log.Warn("删除物理文件失败", "path", abs, "err", err)
	}
	_ = w.store.FinishJob(ctx, job.ID, "succeeded", "")
	w.log.Info("已回收孤儿文件", "file", *job.FileID, "path", relPath)
}
