package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// sourceFileOf 取条目的源文件：歌曲取非转码的 audio 关联，MV 取 video 关联。
func sourceFileOf(entry store.Entry) (store.File, bool) {
	if entry.Kind == "mv" {
		for i := range entry.Relations {
			if entry.Relations[i].Role == "video" {
				return entry.Relations[i].File, true
			}
		}
		return store.File{}, false
	}
	var fallback *store.File
	for i := range entry.Relations {
		rel := entry.Relations[i]
		if rel.Role != "audio" {
			continue
		}
		if rel.Source != "transcoded" {
			return rel.File, true
		}
		if fallback == nil {
			f := rel.File
			fallback = &f
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return store.File{}, false
}

// extractCoverFromSource 从源文件提取封面：
// 歌曲 → 音频文件内嵌封面；MV → 视频首帧（没有内嵌封面时也走首帧）。
func (s *Server) extractCoverFromSource(ctx context.Context, entry store.Entry) ([]store.NewRelation, error) {
	src, ok := sourceFileOf(entry)
	if !ok {
		return nil, fmt.Errorf("该条目没有可用的源文件")
	}
	if entry.Kind == "song" {
		abs, err := s.absMediaPath(src.StoragePath)
		if err != nil {
			return nil, err
		}
		tags, ok := media.ReadTags(abs)
		if !ok || len(tags.Picture) == 0 {
			return nil, fmt.Errorf("源音频里没有内嵌封面")
		}
		return s.coverRelationsFromRaw(ctx, entry.OwnerID, tags.Picture, "extracted")
	}
	return s.videoCoverRelations(ctx, entry.OwnerID, src)
}

// handleExtractCover 从源文件提取封面并替换现有封面（owner 或管理员）。
func (s *Server) handleExtractCover(w http.ResponseWriter, r *http.Request) {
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
	rels, err := s.extractCoverFromSource(r.Context(), entry)
	if err != nil {
		writeProblem(w, http.StatusUnprocessableEntity, "提取封面失败", err.Error())
		return
	}
	if err := s.store.ReplaceCoverRelations(r.Context(), entry.ID, rels); err != nil {
		writeProblem(w, http.StatusInternalServerError, "保存封面失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.extract_cover", "media_entry", entry.ID, nil,
		clientIP(r), r.UserAgent())
	updated, err := s.store.GetEntry(r.Context(), entry.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// handleExtractMeta 从源文件重新读取标签并更新条目元数据（owner 或管理员）。
func (s *Server) handleExtractMeta(w http.ResponseWriter, r *http.Request) {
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
	src, ok := sourceFileOf(entry)
	if !ok {
		writeProblem(w, http.StatusUnprocessableEntity, "提取失败", "该条目没有可用的源文件")
		return
	}
	meta := s.detectFile(src)
	if meta.Source == "none" && meta.Title == nil && meta.Artist == nil && meta.Album == nil {
		writeProblem(w, http.StatusUnprocessableEntity, "提取失败", "源文件里没有可用的标签信息")
		return
	}
	updated, err := s.store.UpdateEntry(r.Context(), entry.ID, store.EntryPatch{
		Title:       meta.Title,
		Artist:      meta.Artist,
		Album:       meta.Album,
		Genre:       meta.Genre,
		TrackNo:     meta.TrackNo,
		ReleaseYear: meta.ReleaseYear,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.extract_meta", "media_entry", entry.ID,
		map[string]any{"source": meta.Source, "title": meta.Title}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, s.entryView(updated))
}
