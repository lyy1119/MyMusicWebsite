package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// handleEntryCover 输出封面。
//
// 封面属于「描述性元数据」：社交平台的抓取器不会带登录态，若这里要求可见性，
// 分享链接的预览卡片就没有图。因此只要条目存在就允许取封面；
// 内容本身（音频/视频流、歌词）仍然按可见性严格校验。
func (s *Server) handleEntryCover(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if err != nil || e.DeletedAt != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	want := r.URL.Query().Get("size")
	// 缺失时按「medium → large → small」逐级回退；medium 缺失会即时从大图生成并入库
	fallbacks := map[string][]string{
		"small":  {"cover_small", "cover_medium", "cover_large"},
		"medium": {"cover_medium", "cover_large", "cover_small"},
		"large":  {"cover_large", "cover_medium", "cover_small"},
	}[want]
	if len(fallbacks) == 0 {
		fallbacks = []string{"cover_large", "cover_medium", "cover_small"}
	}
	// medium 是后加的档位：老条目的封面没有它，这里按需生成一次
	if want == "medium" && !hasCoverRole(e, "cover_medium") {
		if rel, err := s.ensureCoverMedium(r, e); err == nil && rel != nil {
			e.Relations = append(e.Relations, *rel)
		}
	}
	var target *store.File
	for _, role := range fallbacks {
		for i := range e.Relations {
			if e.Relations[i].Role == role {
				target = &e.Relations[i].File
				break
			}
		}
		if target != nil {
			break
		}
	}
	if target == nil {
		writeProblem(w, http.StatusNotFound, "没有封面", "")
		return
	}
	path, err := s.absMediaPath(target.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "封面路径异常", err.Error())
		return
	}
	// 同一条目 URL 可更换封面，按内容校验缓存。
	w.Header().Set("Cache-Control", "public, no-cache")
	w.Header().Set("ETag", `"`+target.SHA256+`"`)
	w.Header().Set("Content-Type", target.MimeType)
	// ?download=1：作为附件下载（文件名「标题 - 封面.ext」）
	if r.URL.Query().Get("download") == "1" {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
		if ext == "" {
			ext = "png"
		}
		w.Header().Set("Content-Disposition", contentDisposition(e.Title+" - 封面."+ext))
		w.Header().Set("Cache-Control", "private, max-age=0")
	}
	http.ServeFile(w, r, path)
}

// handleRegenerateCover 手动触发：用视频首帧重新生成封面。
func (s *Server) handleRegenerateCover(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	entry, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if entry.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能修改自己的条目")
		return
	}
	if err := s.regenerateVideoCover(r.Context(), entry.ID, entry.OwnerID); err != nil {
		writeProblem(w, http.StatusUnprocessableEntity, "生成封面失败", err.Error())
		return
	}
	updated, err := s.store.GetEntry(r.Context(), entry.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.cover_regenerate", "media_entry", entry.ID, nil,
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// hasCoverRole 判断条目是否已有某个封面档位。
func hasCoverRole(e store.Entry, role string) bool {
	for i := range e.Relations {
		if e.Relations[i].Role == role {
			return true
		}
	}
	return false
}

// ensureCoverMedium 为老条目按需补出 128×128 封面：
// 从大图重新渲染一份、按 sha256 去重入库并挂上关系，失败时返回 nil（调用方回退到大图）。
func (s *Server) ensureCoverMedium(r *http.Request, e store.Entry) (*store.Relation, error) {
	var large *store.File
	for i := range e.Relations {
		if e.Relations[i].Role == "cover_large" {
			large = &e.Relations[i].File
			break
		}
	}
	if large == nil {
		return nil, nil
	}
	absPath, err := s.absMediaPath(large.StoragePath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	img, _, err := media.DecodeImage(raw)
	if err != nil {
		return nil, err
	}
	medium, err := media.RenderCover(img, media.CoverMediumSize)
	if err != nil {
		return nil, err
	}
	file, err := s.registerGeneratedBytesCtx(r.Context(), e.OwnerID, "cover_medium"+medium.Ext, medium.Data, medium.MIME)
	if err != nil {
		return nil, err
	}
	added, err := s.store.AddMediumForLarge(r.Context(), e.ID, large.ID, file.ID)
	if err != nil || !added {
		return nil, err
	}
	rel := store.Relation{File: file, Role: "cover_medium"}
	return &rel, nil
}
