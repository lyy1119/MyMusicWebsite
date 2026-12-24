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

// handleTranscodeMissing 给历史 MV 补转 web 版本（后台执行，立即返回排队数量）。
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
	if force && len(scope) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "强制重转需要指定条目（ids）")
		return
	}

	var entries []store.Entry
	var err error
	if force {
		// 强制重转：所有有原始视频的 MV 都重新编码，替换旧的网页版产物
		entries, err = s.store.EntriesHavingRole(r.Context(), "video")
	} else {
		entries, err = s.store.EntriesNeedingWebVideo(r.Context())
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if !media.FFmpegAvailable() {
		writeProblem(w, http.StatusServiceUnavailable, "缺少 ffmpeg", "当前环境没有 ffmpeg，无法转码")
		return
	}
	queued := 0
	entryCount := 0
	seenEntry := make(map[string]bool)
	for _, e := range entries {
		if len(selected) > 0 && !selected[e.ID] {
			continue
		}
		full, err := s.store.GetEntry(r.Context(), e.ID)
		if err != nil {
			continue
		}
		for i := range full.Relations {
			if full.Relations[i].Role == "video" {
				if !seenEntry[e.ID] {
					seenEntry[e.ID] = true
					entryCount++
				}
				videoID := full.Relations[i].File.ID
				// 两档清晰度都补；worker 会跳过已存在的
				s.enqueueTranscodeForce(r.Context(), e.ID, videoID, force,
					"video_web", "video_web_720", "video_web_low")
				queued += 3
				break
			}
		}
	}

	// 无损/Hi-Res 歌曲补 AAC 两档
	var audioEntries []store.Entry
	if force {
		audioEntries, err = s.store.EntriesHavingRole(r.Context(), "audio")
	} else {
		audioEntries, err = s.store.EntriesNeedingWebAudio(r.Context())
	}
	if err != nil {
		s.log.Warn("查询待转码音频失败", "err", err)
	}
	for _, e := range audioEntries {
		if len(selected) > 0 && !selected[e.ID] {
			continue
		}
		full, err := s.store.GetEntry(r.Context(), e.ID)
		if err != nil {
			continue
		}
		for i := range full.Relations {
			rel := full.Relations[i]
			if rel.Role != "audio" || rel.Source == "transcoded" {
				continue
			}
			srcFile := rel.File
			// 源档位：按当前规则重新判定（force 时旧数据可能还是旧档位）
			tier, original := inferTierOf(srcFile)
			if force {
				// 手动重转：先删掉现有转码产物，再按新阶梯重新转码；
				// 否则旧档位（如 128k 流畅、无损 Ogg）会残留，且新档位可能与旧关系冲突
				if _, err := s.store.DeleteTranscodedAudioRelations(r.Context(), e.ID); err != nil {
					s.log.Warn("清理旧转码音频失败", "entry", e.ID, "err", err)
				}
				if err := s.store.UpdateRelationQuality(r.Context(), rel.ID, tier, original); err != nil {
					s.log.Warn("更新源音频档位失败", "entry", e.ID, "err", err)
				}
			} else if q := derefStr(rel.Quality); q != "" && media.TierIndex(q) >= 0 {
				tier, original = q, rel.OriginalQuality
			}
			if !seenEntry[e.ID] {
				seenEntry[e.ID] = true
				entryCount++
			}
			queued += s.enqueueAudioLadder(r.Context(), e.ID, srcFile.ID, tier, force, isFlacSource(srcFile))
			break
		}
	}

	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "maintenance.transcode", "media_entry", "",
		map[string]any{"queued": queued, "entries": entryCount, "scoped": len(scope) > 0},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued, "entries": entryCount})
}
