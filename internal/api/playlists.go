package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func (s *Server) handleListPlaylists(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	page, size := pagination(r, 20)
	items, total, err := s.store.ListPlaylists(r.Context(), user.ID, page, size)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	views, err := s.playlistViews(r, items)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": views, "total": total, "page": page, "page_size": size,
	})
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		Name         string  `json:"name"`
		Description  string  `json:"description"`
		CoverEntryID *string `json:"cover_entry_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > 100 {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "歌单名需为 1-100 字符",
			[]fieldErr{{Field: "name", Code: "invalid", Message: "不能为空且不超过 100 字符"}})
		return
	}

	created, err := s.store.CreatePlaylist(r.Context(), store.Playlist{
		ID: uuid.NewString(), OwnerID: user.ID, Name: name,
		Description: strOrNil(body.Description), CoverEntryID: body.CoverEntryID, Kind: "normal",
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "创建失败", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// playlistDetail 组装歌单详情：条目 + 每个条目的摘要。
func (s *Server) playlistDetail(r *http.Request, playlist store.Playlist) (map[string]any, error) {
	items, err := s.store.PlaylistItems(r.Context(), playlist.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.EntryID)
	}
	entries, err := s.store.EntriesByIDs(r.Context(), ids)
	if err != nil {
		return nil, err
	}

	outItems := make([]map[string]any, 0, len(items))
	for _, it := range items {
		entry, ok := entries[it.EntryID]
		if !ok {
			continue // 条目已删除，歌单里自动跳过
		}
		outItems = append(outItems, map[string]any{
			"id":       it.ID,
			"position": it.Position,
			"added_at": it.AddedAt,
			"entry":    s.entryView(entry),
		})
	}
	coverEntryID := playlist.CoverEntryID
	if coverEntryID == nil {
		// 自动封面：取歌单最上面（position 最小）的条目
		if covers, err := s.store.PlaylistCoverEntryIDs(r.Context(), []string{playlist.ID}); err == nil {
			if id, ok := covers[playlist.ID]; ok {
				coverEntryID = &id
			}
		}
	}
	return map[string]any{
		"id": playlist.ID, "owner_id": playlist.OwnerID, "name": playlist.Name,
		"description": playlist.Description, "cover_entry_id": coverEntryID,
		"kind": playlist.Kind, "item_count": len(outItems),
		"created_at": playlist.CreatedAt, "updated_at": playlist.UpdatedAt,
		"items": outItems,
	}, nil
}

// loadPlaylist 取歌单并做权限校验（拥有者或管理员）。
func (s *Server) loadPlaylist(w http.ResponseWriter, r *http.Request) (store.Playlist, bool) {
	user := userFrom(r)
	playlist, err := s.store.GetPlaylist(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "歌单不存在", "")
		return store.Playlist{}, false
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return store.Playlist{}, false
	}
	if playlist.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能操作自己的歌单")
		return store.Playlist{}, false
	}
	return playlist, true
}

func (s *Server) handleGetPlaylist(w http.ResponseWriter, r *http.Request) {
	playlist, ok := s.loadPlaylist(w, r)
	if !ok {
		return
	}
	detail, err := s.playlistDetail(r, playlist)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdatePlaylist(w http.ResponseWriter, r *http.Request) {
	playlist, ok := s.loadPlaylist(w, r)
	if !ok {
		return
	}
	var body struct {
		Name         *string `json:"name"`
		Description  *string `json:"description"`
		CoverEntryID *string `json:"cover_entry_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if body.Name != nil && (strings.TrimSpace(*body.Name) == "" || len(*body.Name) > 100) {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "歌单名需为 1-100 字符")
		return
	}
	updated, err := s.store.UpdatePlaylist(r.Context(), playlist.ID, store.PlaylistPatch{
		Name: body.Name, Description: body.Description, CoverEntryID: body.CoverEntryID,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	playlist, ok := s.loadPlaylist(w, r)
	if !ok {
		return
	}
	if err := s.store.DeletePlaylist(r.Context(), playlist.ID); err != nil {
		writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAddPlaylistItem(w http.ResponseWriter, r *http.Request) {
	playlist, ok := s.loadPlaylist(w, r)
	if !ok {
		return
	}
	var body struct {
		EntryID  string   `json:"entry_id"`
		Position *float64 `json:"position"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	entry, err := s.store.GetEntry(r.Context(), body.EntryID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err := s.canSeeEntry(userFrom(r), entry); err != nil {
		writeProblem(w, http.StatusForbidden, "无权限", err.Error())
		return
	}

	item, err := s.store.AddPlaylistItem(r.Context(), playlist.ID, body.EntryID, userFrom(r).ID, body.Position)
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "已在歌单中", "同一条目不能重复添加")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "添加失败", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdatePlaylistItem(w http.ResponseWriter, r *http.Request) {
	playlist, ok := s.loadPlaylist(w, r)
	if !ok {
		return
	}
	var body struct {
		Position float64 `json:"position"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	err := s.store.UpdatePlaylistItemPosition(r.Context(), playlist.ID, r.PathValue("itemId"), body.Position)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRemovePlaylistItem(w http.ResponseWriter, r *http.Request) {
	playlist, ok := s.loadPlaylist(w, r)
	if !ok {
		return
	}
	err := s.store.RemovePlaylistItem(r.Context(), playlist.ID, r.PathValue("itemId"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "移除失败", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// canSeeEntry 判断某个条目对当前用户是否可见（自己 / 管理员 / 共享或全局）。
func (s *Server) canSeeEntry(user *store.User, entry store.Entry) error {
	if user == nil {
		return errors.New("未登录")
	}
	if user.Role == "admin" || entry.OwnerID == user.ID {
		return nil
	}
	if entry.Visibility == "shared" || entry.Visibility == "global" {
		return nil
	}
	return errors.New("该条目不可见")
}

// playlistViews 把歌单转成前端视图：cover_entry_id 为空时用「最上面的条目」当自动封面。
func (s *Server) playlistViews(r *http.Request, playlists []store.Playlist) ([]map[string]any, error) {
	ids := make([]string, 0, len(playlists))
	for _, p := range playlists {
		if p.CoverEntryID == nil {
			ids = append(ids, p.ID)
		}
	}
	auto := map[string]string{}
	if len(ids) > 0 {
		var err error
		auto, err = s.store.PlaylistCoverEntryIDs(r.Context(), ids)
		if err != nil {
			return nil, err
		}
	}
	out := make([]map[string]any, 0, len(playlists))
	for _, p := range playlists {
		coverEntryID := p.CoverEntryID
		if coverEntryID == nil {
			if id, ok := auto[p.ID]; ok {
				coverEntryID = &id
			}
		}
		out = append(out, map[string]any{
			"id": p.ID, "owner_id": p.OwnerID, "name": p.Name, "description": p.Description,
			"cover_entry_id": coverEntryID, "kind": p.Kind, "item_count": p.ItemCount,
			"created_at": p.CreatedAt, "updated_at": p.UpdatedAt,
		})
	}
	return out, nil
}
