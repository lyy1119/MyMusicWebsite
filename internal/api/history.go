package api

import (
	"errors"
	"net/http"
	"os"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// handleRecordHistory 上报播放进度（PWA 播放器每 10-30 秒调一次）。
func (s *Server) handleRecordHistory(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		EntryID    string `json:"entry_id"`
		PositionMS int64  `json:"position_ms"`
		DurationMS int64  `json:"duration_ms"`
		Source     string `json:"source"`
		PlaylistID string `json:"playlist_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if body.EntryID == "" || body.PositionMS < 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "entry_id 必填且 position_ms 不能为负")
		return
	}
	if _, err := s.store.GetEntry(r.Context(), body.EntryID); err != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err := s.store.UpsertHistory(r.Context(), user.ID, body.EntryID,
		body.PositionMS, body.DurationMS, body.Source, body.PlaylistID); err != nil {
		writeProblem(w, http.StatusInternalServerError, "记录失败", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListHistory(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	page, size := pagination(r, 20)
	status := r.URL.Query().Get("status")
	if status != "completed" && status != "in_progress" {
		status = "all"
	}
	records, total, err := s.store.ListHistory(r.Context(), user.ID, store.HistoryFilter{
		Status: status, Page: page, PageSize: size,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}

	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		progress := 0.0
		if rec.DurationMS != nil && *rec.DurationMS > 0 {
			progress = float64(rec.PositionMS) / float64(*rec.DurationMS)
			if progress > 1 {
				progress = 1
			}
		}
		items = append(items, map[string]any{
			"entry_id":       rec.EntryID,
			"last_played_at": rec.LastPlayedAt,
			"position_ms":    rec.PositionMS,
			"play_count":     rec.PlayCount,
			"completed":      rec.Completed,
			"source":         rec.Source,
			"progress":       progress,
			"entry": map[string]any{
				"id":          rec.EntryID,
				"title":       rec.Title,
				"artist":      rec.Artist,
				"kind":        rec.Kind,
				"duration_ms": rec.DurationMS,
				"cover_url":   "/api/media/entries/" + rec.EntryID + "/cover?size=large",
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": page, "page_size": size,
	})
}

func (s *Server) handleDeleteHistoryItem(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	err := s.store.DeleteHistoryItem(r.Context(), user.ID, r.PathValue("entryId"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "没有这条记录", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearHistory(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if err := s.store.ClearHistory(r.Context(), user.ID); err != nil {
		writeProblem(w, http.StatusInternalServerError, "清空失败", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleEntryLyrics 返回歌词原文（LRC 或纯文本），供播放页展示。
func (s *Server) handleEntryLyrics(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	var target *store.File
	for i := range e.Relations {
		if e.Relations[i].Role == "lyrics" {
			target = &e.Relations[i].File
			break
		}
	}
	if target == nil {
		writeProblem(w, http.StatusNotFound, "该条目没有歌词", "")
		return
	}
	path, err := s.absMediaPath(target.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "歌词路径异常", err.Error())
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "歌词文件已丢失", "")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}
