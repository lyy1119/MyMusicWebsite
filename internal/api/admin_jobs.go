package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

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
