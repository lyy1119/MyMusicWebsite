package api

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 默认目标响度：-16 LUFS（可在站点设置里用 loudness_target_lufs 调整）。
const defaultLoudnessTargetLUFS = -16.0

// loudnessTargetLUFS 读取站点设置里的目标响度；非法值回退默认 -16 LUFS。
func (s *Server) loudnessTargetLUFS(ctx context.Context) float64 {
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return defaultLoudnessTargetLUFS
	}
	v, ok := asFloat(settings["loudness_target_lufs"])
	if !ok || v > 0 || v < -40 {
		return defaultLoudnessTargetLUFS
	}
	return v
}

// loudnessGain 把「目标响度 - 实测响度」的分贝差换算成线性振幅增益：
// G = 10^((L_target - L_track) / 20)，并限制在 0.1 ~ 10 之间（避免静音/极低响度时增益过大）。
func loudnessGain(lufs, target float64) float64 {
	g := math.Pow(10, (target-lufs)/20)
	if g < 0.1 {
		g = 0.1
	}
	if g > 10 {
		g = 10
	}
	return math.Round(g*1000) / 1000
}

// computeGain 用指定的音频/视频文件做响度分析，并把增益写回条目。
func (s *Server) computeGain(ctx context.Context, entryID, fileID string) error {
	file, err := s.store.GetFile(ctx, fileID)
	if err != nil {
		return err
	}
	path, err := s.absMediaPath(file.StoragePath)
	if err != nil {
		return err
	}
	lufs, err := media.MeasureLoudness(ctx, path)
	if err != nil {
		return err
	}
	gain := loudnessGain(lufs, s.loudnessTargetLUFS(ctx))
	if err := s.store.UpdateEntryGain(ctx, entryID, gain); err != nil {
		return err
	}
	s.log.Info("已计算响度增益", "entry", entryID, "file", fileID, "lufs", lufs, "gain", gain)
	return nil
}

// scheduleGainForSource 初次导入 / 换源后，按「原文件」在后台计算增益（不阻塞请求）。
func (s *Server) scheduleGainForSource(entryID, fileID string) {
	if !media.FFmpegAvailable() || entryID == "" || fileID == "" {
		return
	}
	s.gainTasks.Add(1)
	go func() {
		defer s.gainTasks.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if err := s.computeGain(ctx, entryID, fileID); err != nil {
			s.log.Warn("计算响度增益失败", "entry", entryID, "file", fileID, "err", err)
		}
	}()
}

// scheduleGainForLowestQuality 后台手动触发：每首取最低音质文件分析（省时间），依次处理。
func (s *Server) scheduleGainForLowestQuality(entries []store.Entry) int {
	if !media.FFmpegAvailable() {
		return 0
	}
	type item struct {
		entryID string
		fileID  string
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		file, ok := lowestQualityPlaybackFile(e)
		if !ok {
			continue
		}
		items = append(items, item{entryID: e.ID, fileID: file.ID})
	}
	if len(items) == 0 {
		return 0
	}
	s.gainTasks.Add(1)
	go func() {
		defer s.gainTasks.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
		defer cancel()
		for _, it := range items {
			if err := s.computeGain(ctx, it.entryID, it.fileID); err != nil {
				s.log.Warn("计算响度增益失败", "entry", it.entryID, "file", it.fileID, "err", err)
			}
		}
	}()
	return len(items)
}

// lowestQualityPlaybackFile 取条目「最低音质」的可播放文件：
// 歌曲取档位最低的 audio 关联（同档位优先转码产物），MV 取最低的网页版清晰度，最后回退原始视频。
func lowestQualityPlaybackFile(e store.Entry) (store.File, bool) {
	if e.Kind == "mv" {
		for _, role := range []string{"video_web_low", "video_web_720", "video_web", "video"} {
			for i := range e.Relations {
				if e.Relations[i].Role == role {
					return e.Relations[i].File, true
				}
			}
		}
		return store.File{}, false
	}
	var best *store.Relation
	bestRank := math.MaxInt
	for i := range e.Relations {
		rel := &e.Relations[i]
		if rel.Role != "audio" {
			continue
		}
		rank := -1
		if rel.Quality != nil {
			rank = media.TierIndex(*rel.Quality)
		}
		if rank < 0 {
			rank = math.MaxInt / 2 // 未知档位（如历史数据）排在已知档位之后
		}
		if best == nil || rank < bestRank ||
			(rank == bestRank && rel.Source == "transcoded" && best.Source != "transcoded") {
			best = rel
			bestRank = rank
		}
	}
	if best == nil {
		return store.File{}, false
	}
	return best.File, true
}

// handleComputeLoudness 管理台手动触发响度计算（可带 {ids} 只处理所选条目；不带则处理全部）。
func (s *Server) handleComputeLoudness(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
			return
		}
	}
	if len(body.IDs) > 500 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多操作 500 个条目")
		return
	}
	if !media.FFmpegAvailable() {
		writeProblem(w, http.StatusServiceUnavailable, "缺少 ffmpeg", "当前环境没有 ffmpeg，无法分析响度")
		return
	}
	var entries []store.Entry
	if len(body.IDs) > 0 {
		for _, id := range body.IDs {
			if id == "" {
				continue
			}
			e, err := s.store.GetEntry(r.Context(), id)
			if err != nil {
				continue
			}
			entries = append(entries, e)
		}
	} else {
		audioEntries, err := s.store.EntriesHavingRole(r.Context(), "audio")
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
			return
		}
		videoEntries, err := s.store.EntriesHavingRole(r.Context(), "video")
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
			return
		}
		seen := map[string]bool{}
		for _, e := range append(audioEntries, videoEntries...) {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			entries = append(entries, e)
		}
	}
	queued := s.scheduleGainForLowestQuality(entries)
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "maintenance.loudness", "media_entry", "",
		map[string]any{"queued": queued, "scoped": len(body.IDs) > 0}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued, "entries": len(entries)})
}
