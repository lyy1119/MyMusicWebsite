package api

import (
	"encoding/json"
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
		case audioBurst, videoBurst, audioRate, videoRate:
			if !validStreamNumber(k, v) {
				msg := "传输倍率须为 1 到 5 之间的数字"
				if k == audioBurst || k == videoBurst {
					msg = "起播缓冲须为 1 到 60 之间的整数秒"
				}
				fields = append(fields, fieldErr{Field: k, Code: "invalid", Message: msg})
				continue
			}
			clean[k] = v
		case "guest_access_enabled", "auto_transcode", "hls_enabled", "stream_limit_enabled":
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
	s.settingsMu.Lock()
	settings, err := s.store.UpdateSettings(r.Context(), clean, actor.ID)
	if err == nil {
		s.hlsEnabled.Store(settings["hls_enabled"] != false)
	}
	s.settingsMu.Unlock()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "保存失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), actor.ID, "settings.update", "settings", "", clean, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, settings)
}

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
