package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 单歌曲多 MV：歌曲与 MV 的挂载关系由 entry_mv_links 保存。
//
//	GET    /api/media/entries/{id}/mvs          该歌曲挂载的 MV 列表
//	POST   /api/media/entries/{id}/mvs          挂载一个 MV（body: {mv_id}）
//	DELETE /api/media/entries/{id}/mvs/{mvId}   解除挂载（只删这条关系）
//
// 仅条目的所有者或管理员可改；audience 不允许操作。

// handleListEntryMVs 返回某歌曲挂载的 MV 列表（沿用条目可见性规则）。
func (s *Server) handleListEntryMVs(w http.ResponseWriter, r *http.Request) {
	song, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && song.DeletedAt != nil) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if err := s.checkEntryVisible(r.Context(), userFrom(r), song); err != nil {
		writeProblem(w, http.StatusForbidden, "无法查看", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      linkedMVsPayload(song),
		"linked_ids": linkedMVIDs(song),
	})
}

// handleLinkEntryMV 把某个 MV 挂到歌曲下。
func (s *Server) handleLinkEntryMV(w http.ResponseWriter, r *http.Request) {
	song, ok := s.managedSongForMVs(w, r)
	if !ok {
		return
	}
	var body struct {
		MVEntryID string `json:"mv_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	mvID := strings.TrimSpace(body.MVEntryID)
	if mvID == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "mv_id 不能为空")
		return
	}
	if mvID == song.ID {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "不能挂载到自己身上")
		return
	}
	mv, err := s.store.GetEntry(r.Context(), mvID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && mv.DeletedAt != nil) {
		writeProblem(w, http.StatusNotFound, "MV 不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if mv.Kind != "mv" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "只能挂载 MV 类型的条目")
		return
	}
	if err := s.checkEntryVisible(r.Context(), userFrom(r), mv); err != nil {
		writeProblem(w, http.StatusForbidden, "无法挂载", err.Error())
		return
	}

	if err := s.store.LinkEntryMV(r.Context(), song.ID, mv.ID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeProblem(w, http.StatusConflict, "挂载失败", "该 MV 已经挂载在这首歌上了")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "挂载失败", err.Error())
		return
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "entry.mv.link", "media_entry", song.ID,
		map[string]any{"mv_id": mv.ID}, clientIP(r), r.UserAgent())

	updated, err := s.store.GetEntry(r.Context(), song.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// handleUnlinkEntryMV 解除某个 MV 与歌曲的挂载（只删这条关系）。
func (s *Server) handleUnlinkEntryMV(w http.ResponseWriter, r *http.Request) {
	song, ok := s.managedSongForMVs(w, r)
	if !ok {
		return
	}
	mvID := strings.TrimSpace(r.PathValue("mvId"))
	if mvID == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "缺少 mv_id")
		return
	}
	if err := s.store.UnlinkEntryMV(r.Context(), song.ID, mvID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeProblem(w, http.StatusNotFound, "没有这条挂载关系", "")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "解除挂载失败", err.Error())
		return
	}
	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "entry.mv.unlink", "media_entry", song.ID,
		map[string]any{"mv_id": mvID}, clientIP(r), r.UserAgent())

	updated, err := s.store.GetEntry(r.Context(), song.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// managedSongForMVs 校验：条目存在、是歌曲、当前用户可管理（所有者/管理员、非听众）。
func (s *Server) managedSongForMVs(w http.ResponseWriter, r *http.Request) (store.Entry, bool) {
	user := userFrom(r)
	song, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && song.DeletedAt != nil) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return store.Entry{}, false
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return store.Entry{}, false
	}
	if song.Kind != "song" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "只有歌曲可以挂载 MV")
		return store.Entry{}, false
	}
	if user.Role == "audience" {
		writeProblem(w, http.StatusForbidden, "无权限", "听众角色不能修改作品")
		return store.Entry{}, false
	}
	if user.ID != song.OwnerID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能修改自己的条目")
		return store.Entry{}, false
	}
	return song, true
}

// linkedMVIDs 取挂载的 MV id 列表。
func linkedMVIDs(e store.Entry) []string {
	out := make([]string, 0, len(e.LinkedMVs))
	for _, mv := range e.LinkedMVs {
		out = append(out, mv.ID)
	}
	return out
}

// linkedMVsPayload 生成挂载列表的前端视图（与 entryView 里的 linked_mvs 保持一致）。
func linkedMVsPayload(e store.Entry) []map[string]any {
	out := make([]map[string]any, 0, len(e.LinkedMVs))
	for _, mv := range e.LinkedMVs {
		out = append(out, map[string]any{
			"id": mv.ID, "title": mv.Title, "artist": mv.Artist,
			"duration_ms": mv.DurationMS, "has_cover": mv.HasCover,
			"video_label": videoQualityLabel(mv.MaxVideoHeight),
			"cover_url":   "/api/media/entries/" + mv.ID + "/cover?size=medium",
		})
	}
	return out
}
