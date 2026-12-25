package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func (s *Server) handleTriggerGC(w http.ResponseWriter, r *http.Request) {
	retention := 24
	if settings, err := s.store.GetSettings(r.Context()); err == nil {
		if n, ok := asInt(settings["gc_retention_hours"]); ok {
			retention = int(n)
		}
	}
	queued, err := s.store.EnqueueGCOrphans(r.Context(), retention)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "无可清理文件", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "触发回收失败", err.Error())
		return
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "maintenance.gc", "file", "",
		map[string]any{"queued": queued, "retention_hours": retention}, clientIP(r), r.UserAgent())
	if queued > 0 && s.gcTrigger != nil {
		go s.gcTrigger(context.Background())
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued})
}

// handleBackfillCovers 给「有视频但没封面」的历史条目批量补首帧封面（走同一个任务队列）。
func (s *Server) handleBackfillCovers(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	var entries []store.Entry
	var err error
	if force {
		entries, err = s.store.EntriesHavingRole(r.Context(), "video")
	} else {
		entries, err = s.store.EntriesNeedingCover(r.Context())
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	queued := 0
	for _, e := range entries {
		full, err := s.store.GetEntry(r.Context(), e.ID)
		if err != nil {
			continue
		}
		for i := range full.Relations {
			if full.Relations[i].Role == "video" {
				s.enqueueTranscode(r.Context(), e.ID, full.Relations[i].File.ID, "cover")
				queued++
				break
			}
		}
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "maintenance.covers", "system", "backfill",
		map[string]any{"queued": queued}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued})
}

// handleTranscodeMissing 补齐历史作品或强制重转选定条目（后台执行，立即返回排队数量）。
func (s *Server) handleTranscodeMissing(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	// 可选：只处理指定的条目（管理台多选后「强制重转」只作用于所选条目）
	var body struct {
		IDs []string `json:"ids"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
			return
		}
	}
	scope := body.IDs
	if len(scope) > 500 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多操作 500 个条目")
		return
	}
	selected := make(map[string]bool, len(scope))
	for _, id := range scope {
		if id != "" {
			selected[id] = true
		}
	}
	if (force || len(scope) > 0) && len(selected) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "强制重转需要指定条目（ids）")
		return
	}

	if !media.FFmpegAvailable() {
		writeProblem(w, http.StatusServiceUnavailable, "缺少 ffmpeg", "当前环境没有 ffmpeg，无法转码")
		return
	}
	ctx := r.Context()
	// 批量重转只读取选定作品。普通补齐先筛出尚无播放副本的条目。
	ids := selected
	if !force {
		videos, err := s.store.EntriesNeedingWebVideo(ctx)
		if err != nil {
			writeProblem(w, 500, "查询失败", err.Error())
			return
		}
		songs, err := s.store.EntriesNeedingWebAudio(ctx)
		if err != nil {
			writeProblem(w, 500, "查询失败", err.Error())
			return
		}
		ids = make(map[string]bool)
		for _, item := range append(videos, songs...) {
			if len(selected) == 0 || selected[item.ID] {
				ids[item.ID] = true
			}
		}
	}
	queued, entryCount := 0, 0
	for id := range ids {
		e, err := s.store.GetEntry(ctx, id)
		if err != nil {
			continue
		}
		if n := s.enqueueEntryTranscode(ctx, e, force); n > 0 {
			queued += n
			entryCount++
		}
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "maintenance.transcode", "media_entry", "",
		map[string]any{"queued": queued, "entries": entryCount, "scoped": len(scope) > 0},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued, "entries": entryCount})
}
