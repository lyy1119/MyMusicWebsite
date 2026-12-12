package api

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// handleCreateLyric 把一个已上传的歌词文件登记进歌词库（文件层面已按 sha256 去重）。
func (s *Server) handleCreateLyric(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		FileID     string `json:"file_id"`
		Name       string `json:"name"`
		Visibility string `json:"visibility"`
		Encoding   string `json:"encoding"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	file, ok := s.ownedFile(w, r, body.FileID)
	if !ok {
		return
	}
	if file.Kind != "lyrics" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "该文件不是歌词文件（支持 .lrc / .txt）")
		return
	}
	visibility := firstNonEmpty(body.Visibility, "private")
	if visibility != "private" && visibility != "public" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "可见性只能是 private 或 public")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		if file.OriginalName != nil {
			name = *file.OriginalName
		} else {
			name = "未命名歌词"
		}
	}

	// 编码：auto 时立刻探测一次并记录结果，方便界面显示与人工纠正
	encoding := media.NormalizeEncoding(body.Encoding)
	if encoding == media.EncAuto {
		if detected := s.detectLyricEncoding(file); detected != media.EncAuto {
			encoding = detected
		}
	}

	created, err := s.store.CreateLyric(r.Context(), store.Lyric{
		ID: uuid.NewString(), OwnerID: user.ID, FileID: file.ID,
		Name: name, Visibility: visibility, Encoding: encoding,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "登记失败", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListLyrics(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	page, size := pagination(r, 20)
	q := r.URL.Query()
	items, total, err := s.store.ListLyrics(r.Context(), store.LyricFilter{
		Query: q.Get("q"), Mine: q.Get("mine") == "1",
		Page: page, PageSize: size,
		ViewerID: user.ID, ViewerIsAdmin: user.Role == "admin",
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": page, "page_size": size,
	})
}

func (s *Server) handleUpdateLyric(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	current, err := s.store.GetLyric(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "歌词不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if current.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能修改自己的歌词")
		return
	}

	var body struct {
		Name       *string `json:"name"`
		Visibility *string `json:"visibility"`
		Encoding   *string `json:"encoding"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if body.Visibility != nil && *body.Visibility != "private" && *body.Visibility != "public" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "可见性只能是 private 或 public")
		return
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "名称不能为空")
		return
	}
	if body.Encoding != nil {
		normalized := media.NormalizeEncoding(*body.Encoding)
		allowed := false
		for _, option := range media.EncodingOptions {
			if option == normalized {
				allowed = true
				break
			}
		}
		if !allowed {
			writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "不支持的编码")
			return
		}
		body.Encoding = &normalized
	}
	updated, err := s.store.UpdateLyric(r.Context(), current.ID, body.Name, body.Visibility, body.Encoding)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteLyric(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	current, err := s.store.GetLyric(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "歌词不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if current.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能删除自己的歌词")
		return
	}
	if err := s.store.DeleteLyric(r.Context(), current.ID); err != nil {
		writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
		return
	}
	// 同时摘掉所有指向这个文件的歌词关联：否则条目会留下「挂了歌词但库里没记录」的孤儿状态，
	// 前端编辑弹窗也就无法把「不挂歌词」表达出来。
	if err := s.store.DetachLyricsFile(r.Context(), current.FileID); err != nil {
		s.log.Warn("摘除歌词关联失败", "lyric", current.ID, "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

// detectLyricEncoding 读文件头判断编码（读全量，歌词文件都不大）。
func (s *Server) detectLyricEncoding(file store.File) string {
	path, err := s.absMediaPath(file.StoragePath)
	if err != nil {
		return media.EncAuto
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return media.EncAuto
	}
	_, used, err := media.DecodeLyrics(raw, media.EncAuto)
	if err != nil {
		return media.EncAuto
	}
	return used
}

// replaceLyrics 把条目的歌词关联替换为指定歌词文件；fileID 为空表示解除。
func (s *Server) replaceLyrics(r *http.Request, entryID, fileID string) error {
	if err := s.store.DeleteEntryRelationsByRole(r.Context(), entryID, "lyrics"); err != nil {
		return err
	}
	if fileID == "" {
		return nil
	}
	return s.store.AddRelation(r.Context(), entryID, store.NewRelation{
		FileID: fileID, Role: "lyrics", Source: "upload",
	})
}

// handleLyricDownload 下载歌词原始文件（保留原始文件名与扩展名）。
//
// 权限：上传者与管理员**始终可以**下载；其他人仅当歌词是公开的。
// 和媒体下载一样，浏览器是直接导航到该地址，令牌只能走 ?access_token=（见 isMediaReadPath）。
func (s *Server) handleLyricDownload(w http.ResponseWriter, r *http.Request) {
	lyric, err := s.store.GetLyric(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "歌词不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}

	user := userFrom(r)
	isOwner := user != nil && (user.ID == lyric.OwnerID || user.Role == "admin")
	if !isOwner && lyric.Visibility != "public" {
		if user == nil {
			writeProblem(w, http.StatusUnauthorized, "需要登录", "这份歌词没有公开")
			return
		}
		writeProblem(w, http.StatusForbidden, "无权限", "这份歌词没有公开")
		return
	}

	file, err := s.store.GetFile(r.Context(), lyric.FileID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "歌词文件已丢失", "")
		return
	}
	absPath, err := s.absMediaPath(file.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "文件路径异常", err.Error())
		return
	}
	f, err := os.Open(absPath)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "歌词文件已丢失", "")
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "读取失败", err.Error())
		return
	}

	name := lyric.Name
	if file.OriginalName != nil && strings.TrimSpace(*file.OriginalName) != "" {
		name = *file.OriginalName
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", contentDisposition(name))
	http.ServeContent(w, r, name, stat.ModTime(), f)
}
