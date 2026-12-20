package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lyy1119/MyMusicWebsite/internal/media"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

const singleShotMaxBytes int64 = 32 << 20 // 32 MB，超过走 tus 分片

// handleHealth 探活：顺带报告 SQLite 与缓存（Redis/内存）的可用性。
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	sqliteState := "ok"
	if err := s.store.Ping(r.Context()); err != nil {
		sqliteState = "down"
	}
	cacheState := "degraded"
	if s.cfg.RedisURL != "" {
		cacheState = "ok"
		if err := s.kv.Set(r.Context(), "health:probe", "1", 5*time.Second); err != nil {
			cacheState = "down"
		}
	}
	status := "ok"
	if sqliteState != "ok" {
		status = "error"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         status,
		"version":        Version,
		"uptime_seconds": int64(time.Since(s.started).Seconds()),
		"dependencies": map[string]string{
			"sqlite":  sqliteState,
			"redis":   cacheState,
			"ffmpeg":  ffmpegState(),
			"ffprobe": ffprobeState(),
		},
		"media": map[string]any{
			"h264_encoder": media.H264Encoder(),
		},
	})
}

// handlePublicConfig 前端启动读取的公开配置，不含任何敏感项。
func (s *Server) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	settings, _ := s.store.GetSettings(r.Context())
	siteName, _ := settings["site_name"].(string)
	if siteName == "" {
		siteName = "MyMusicWebsite"
	}
	regOpen, _ := settings["registration_open"].(bool)
	writeJSON(w, http.StatusOK, map[string]any{
		"site_name":         siteName,
		"registration_open": regOpen,
		"max_upload_bytes":  -1,
		"upload": map[string]any{
			"single_shot_max_bytes":   singleShotMaxBytes,
			"recommended_chunk_bytes": 8 << 20,
			"chunked":                 map[string]any{"enabled": true, "protocol": "tus", "version": "1.0.0"},
		},
		"themes": map[string]any{
			"builtin":        []string{"light", "dark"},
			"custom_enabled": false,
		},
		"features": map[string]bool{
			"totp":           false,
			"custom_themes":  false,
			"video":          true,
			"listen_history": true,
		},
	})
}

// ---------------------------------------------------------------- 站点设置

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "读取设置失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// handleUpdateSettings 只接受白名单键，避免管理端写入任意配置。
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if len(body) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "没有要更新的设置项")
		return
	}

	fields := []fieldErr{}
	clean := map[string]any{}
	for k, v := range body {
		switch k {
		case "site_name":
			str, ok := v.(string)
			if !ok || str == "" || len(str) > 64 {
				fields = append(fields, fieldErr{Field: "site_name", Code: "invalid", Message: "需为 1-64 字符的字符串"})
				continue
			}
			clean[k] = str
		case "registration_open":
			b, ok := v.(bool)
			if !ok {
				fields = append(fields, fieldErr{Field: "registration_open", Code: "invalid", Message: "需为布尔值"})
				continue
			}
			clean[k] = b
		case "default_upload_limit_bytes":
			n, ok := asInt(v)
			if !ok || n < -1 {
				fields = append(fields, fieldErr{Field: k, Code: "invalid", Message: "需为不小于 -1 的整数"})
				continue
			}
			clean[k] = n
		case "guest_access_enabled", "auto_transcode":
			b, ok := v.(bool)
			if !ok {
				fields = append(fields, fieldErr{Field: k, Code: "invalid", Message: "需为布尔值"})
				continue
			}
			clean[k] = b
		case "lyrics_encoding":
			str, ok := v.(string)
			raw := strings.ToLower(strings.TrimSpace(str))
			normalized := media.NormalizeEncoding(raw)
			allowed := false
			for _, option := range media.EncodingOptions {
				if option == normalized {
					allowed = true
					break
				}
			}
			// NormalizeEncoding 对未知值会回退成 auto，这里要区分「显式写了 auto」和「写了非法值」
			explicitAuto := raw == "" || raw == "auto" || raw == "detect"
			if !ok || !allowed || (normalized == media.EncAuto && !explicitAuto) {
				fields = append(fields, fieldErr{Field: k, Code: "invalid",
					Message: "只能是 auto/utf-8/gb18030/big5/utf-16le/utf-16be"})
				continue
			}
			clean[k] = normalized
		case "gc_retention_hours":
			n, ok := asInt(v)
			if !ok || n < 0 || n > 24*365 {
				fields = append(fields, fieldErr{Field: k, Code: "invalid", Message: "需为 0-8760 的整数"})
				continue
			}
			clean[k] = n
		case "loudness_target_lufs":
			f, ok := asFloat(v)
			if !ok || f > 0 || f < -40 {
				fields = append(fields, fieldErr{Field: k, Code: "invalid", Message: "需为 -40 到 0 之间的 LUFS 数值"})
				continue
			}
			clean[k] = f
		default:
			// 前端会把 GET 拿到的整个设置对象回传，未知键直接忽略，
			// 避免新增内部配置项后管理页保存失败。
			s.log.Warn("忽略未知的设置项", "key", k)
		}
	}
	if len(fields) > 0 {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "请检查配置项", fields)
		return
	}

	actor := userFrom(r)
	settings, err := s.store.UpdateSettings(r.Context(), clean, actor.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "保存失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), actor.ID, "settings.update", "settings", "", clean, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, settings)
}

// ---------------------------------------------------------------- 审计与统计

type auditPage struct {
	Items    []store.AuditLog `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	page, size := pagination(r, 20)
	q := r.URL.Query()
	items, total, err := s.store.ListAuditLogs(r.Context(), store.AuditFilter{
		Action:     q.Get("action"),
		TargetType: q.Get("target_type"),
		Page:       page,
		PageSize:   size,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, auditPage{Items: items, Total: total, Page: page, PageSize: size})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.Stats(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "统计失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// ---------------------------------------------------------------- 任务与运维

// jobView 在任务本身之外附带「这条任务在做什么」的信息：
// 目标条目、源文件、变体（目标档位/清晰度）、是否强制重转。
type jobView struct {
	store.Job
	EntryTitle      string `json:"entry_title,omitempty"`
	EntryKind       string `json:"entry_kind,omitempty"`
	FileName        string `json:"file_name,omitempty"`
	FileCodec       string `json:"file_codec,omitempty"`
	FileBitrateKbps *int64 `json:"file_bitrate_kbps,omitempty"`
	FileSizeBytes   *int64 `json:"file_size_bytes,omitempty"`
	Variant         string `json:"variant,omitempty"`
	VariantLabel    string `json:"variant_label,omitempty"`
	Force           bool   `json:"force,omitempty"`
}

type jobPage struct {
	Items    []jobView `json:"items"`
	Total    int64     `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	page, size := pagination(r, 20)
	q := r.URL.Query()
	items, total, err := s.store.ListJobs(r.Context(), store.JobFilter{
		Status:   q.Get("status"),
		JobType:  q.Get("job_type"),
		Page:     page,
		PageSize: size,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	views := make([]jobView, 0, len(items))
	entryCache := map[string]*store.Entry{}
	fileCache := map[string]*store.File{}
	for _, job := range items {
		view := jobView{Job: job}
		// 解析 payload：转码变体 + 是否强制
		if job.Payload != nil && *job.Payload != "" {
			var payload struct {
				Variant string `json:"variant"`
				Force   bool   `json:"force"`
				Path    string `json:"path"`
			}
			if err := json.Unmarshal([]byte(*job.Payload), &payload); err == nil {
				view.Variant = payload.Variant
				view.Force = payload.Force
				switch {
				case payload.Variant != "":
					view.VariantLabel = transcodeVariantLabel(payload.Variant)
				case payload.Path != "":
					view.VariantLabel = "回收文件 " + payload.Path
				}
			}
		}
		if view.VariantLabel == "" && job.TargetQuality != nil && *job.TargetQuality != "" {
			view.VariantLabel = qualityLabelOf(*job.TargetQuality)
		}
		// 目标条目
		if job.EntryID != nil && *job.EntryID != "" {
			entry, ok := entryCache[*job.EntryID]
			if !ok {
				if e, err := s.store.GetEntry(r.Context(), *job.EntryID); err == nil {
					entry = &e
				}
				entryCache[*job.EntryID] = entry
			}
			if entry != nil {
				view.EntryTitle = entry.Title
				view.EntryKind = entry.Kind
			}
		}
		// 源文件
		if job.FileID != nil && *job.FileID != "" {
			file, ok := fileCache[*job.FileID]
			if !ok {
				if f, err := s.store.GetFile(r.Context(), *job.FileID); err == nil {
					file = &f
				}
				fileCache[*job.FileID] = file
			}
			if file != nil {
				if file.OriginalName != nil {
					view.FileName = *file.OriginalName
				}
				if file.Codec != nil {
					view.FileCodec = *file.Codec
				}
				view.FileBitrateKbps = file.BitrateKbps
				view.FileSizeBytes = &file.SizeBytes
			}
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, jobPage{Items: views, Total: total, Page: page, PageSize: size})
}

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

func ffmpegState() string {
	if media.FFmpegAvailable() {
		return "ok"
	}
	return "missing"
}

func ffprobeState() string {
	if media.ProbeAvailable() {
		return "ok"
	}
	return "missing"
}

// asFloat 兼容 JSON 解出的 float64 与整数。
func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// asInt 兼容 JSON 解出的 float64 与整数。
func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), n == float64(int64(n))
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}

// handleSpeedTest 返回指定字节数的数据流，用于排查「上传/下载慢到底卡在哪一层」：
// 直接打后端、以及经过反向代理各测一次，对比即可判断瓶颈在应用还是网络/代理。
// 仅管理员可用，最多 64 MiB，避免被当成流量放大器。
func (s *Server) handleSpeedTest(w http.ResponseWriter, r *http.Request) {
	size := queryInt(r, "bytes", 8<<20)
	if size < 1 {
		size = 1
	}
	if size > 64<<20 {
		size = 64 << 20
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(size))
	// 明确禁止缓存，测速必须每次都真实传输
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.WriteHeader(http.StatusOK)

	buf := make([]byte, 64<<10)
	left := size
	for left > 0 {
		n := len(buf)
		if left < n {
			n = left
		}
		written, err := w.Write(buf[:n])
		if err != nil {
			return
		}
		left -= written
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
}

// transcodeVariantLabel 把转码变体名转成管理台可读的目标描述。
func transcodeVariantLabel(variant string) string {
	if variant == "cover" {
		return "视频首帧封面"
	}
	target, ok := transcodeTargets[variant]
	if !ok {
		return variant
	}
	if target.kind == "audio" {
		label := qualityLabelOf(target.quality)
		if target.flacBits > 0 {
			return fmt.Sprintf("%s（FLAC %dbit/%gkHz）", label, target.flacBits, float64(target.flacRate)/1000)
		}
		if target.bitrate != "" {
			return fmt.Sprintf("%s（%s）", label, target.bitrate)
		}
		return label
	}
	return fmt.Sprintf("网页版 %dp（≤%dkbps）", target.maxH, target.maxKbps)
}

func qualityLabelOf(quality string) string {
	switch quality {
	case "fluent":
		return "流畅"
	case "standard":
		return "标准"
	case "hq":
		return "高品质"
	case "lossless":
		return "无损"
	case "hires":
		return "Hi-Res"
	case "lossless_ogg":
		return "无损 Ogg"
	}
	return quality
}

// handleDeleteJobs 清除任务队列里选中的任务（管理员）。
// include_running=true 时连运行中的任务一起删除；否则运行中的任务保留，返回在 skipped 里。
func (s *Server) handleDeleteJobs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs            []string `json:"ids"`
		IncludeRunning bool     `json:"include_running"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if len(body.IDs) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "ids 不能为空")
		return
	}
	if len(body.IDs) > 500 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多清除 500 个任务")
		return
	}
	deleted, skipped, err := s.store.DeleteJobs(r.Context(), body.IDs, body.IncludeRunning)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "清除失败", err.Error())
		return
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "jobs.delete", "media_jobs", "",
		map[string]any{"requested": len(body.IDs), "deleted": deleted, "skipped": len(skipped),
			"include_running": body.IncludeRunning},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": deleted, "skipped": skipped, "total": len(body.IDs),
	})
}

// handleClearAllJobs 清空任务队列（管理员）。include_running=false 时保留运行中的任务。
func (s *Server) handleClearAllJobs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IncludeRunning bool `json:"include_running"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
			return
		}
	}
	deleted, err := s.store.DeleteAllJobs(r.Context(), body.IncludeRunning)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "清空失败", err.Error())
		return
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "jobs.clear_all", "media_jobs", "",
		map[string]any{"deleted": deleted, "include_running": body.IncludeRunning},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

// handleClearFinishedJobs 一键清除已完成与失败的任务（管理员）。
// include_running=true 时连运行中的任务一起清除。
func (s *Server) handleClearFinishedJobs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IncludeRunning bool `json:"include_running"`
	}
	// 允许空 body（没有 include_running 时按 false 处理）
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
			return
		}
	}
	deleted, err := s.store.DeleteFinishedJobs(r.Context(), body.IncludeRunning)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "清除失败", err.Error())
		return
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "jobs.clear_finished", "media_jobs", "",
		map[string]any{"deleted": deleted, "include_running": body.IncludeRunning},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}
