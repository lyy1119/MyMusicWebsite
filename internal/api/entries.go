package api

import (
	"errors"
	"net/http"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func (s *Server) handleListEntries(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	page, size := pagination(r, 20)
	q := r.URL.Query()
	entries, total, err := s.store.ListEntries(r.Context(), store.EntryFilter{
		Query: q.Get("q"), Kind: q.Get("kind"), Visibility: q.Get("visibility"),
		OwnerID: q.Get("owner_id"), Sort: q.Get("sort"),
		Page: page, PageSize: size,
		ViewerID: user.ID, ViewerIsAdmin: user.Role == "admin",
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	items := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		items = append(items, s.entryView(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": page, "page_size": size,
	})
}

func (s *Server) handleGetEntry(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && e.DeletedAt != nil) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if err := s.checkEntryVisible(r.Context(), userFrom(r), e); err != nil {
		status := http.StatusForbidden
		if userFrom(r) == nil {
			status = http.StatusUnauthorized
		}
		writeProblem(w, status, "无法查看", err.Error())
		return
	}
	view := s.entryView(e)
	if lyric, err := s.store.LyricOfEntry(r.Context(), e.ID); err == nil {
		view["lyrics"] = lyric
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleUpdateEntry(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	id := r.PathValue("id")
	current, err := s.store.GetEntry(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if current.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能修改自己的条目")
		return
	}

	var body struct {
		OwnerID          *string `json:"owner_id"`
		Title            *string `json:"title"`
		Artist           *string `json:"artist"`
		Album            *string `json:"album"`
		Genre            *string `json:"genre"`
		Description      *string `json:"description"`
		AdminNote        *string `json:"admin_note"`
		Visibility       *string `json:"visibility"`
		Downloadable     *bool   `json:"downloadable"`
		TrackNo          *int64  `json:"track_no"`
		ReleaseYear      *int64  `json:"release_year"`
		LyricsID         *string `json:"lyrics_id"`
		LinkedEntryID    *string `json:"linked_entry_id"`
		CoverFileID      *string `json:"cover_file_id"`
		CoverFromEntryID *string `json:"cover_from_entry_id"`
		// AllowedQualities 画质白名单：{"audio":[...],"video":[...]}
		// 传 null 表示清除限制（恢复全部允许）
		AllowedQualities *map[string][]string `json:"allowed_qualities"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if body.Visibility != nil && *body.Visibility != "private" && *body.Visibility != "shared" && *body.Visibility != "global" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 取值不合法")
		return
	}
	if body.AdminNote != nil && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "管理员备注仅管理员可改")
		return
	}
	// 把条目分配给某个用户（转移归属）只有管理员可以做
	if body.OwnerID != nil {
		if user.Role != "admin" {
			writeProblem(w, http.StatusForbidden, "无权限", "只有管理员可以转移条目归属")
			return
		}
		if _, err := s.store.GetUser(r.Context(), *body.OwnerID); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "目标用户不存在")
			return
		}
	}

	// 画质白名单：严格校验取值，防止写入未知档位
	var allowedQualitiesJSON *string
	if body.AllowedQualities != nil {
		encoded, msg := validateAllowedQualities(*body.AllowedQualities)
		if msg != "" {
			writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", msg)
			return
		}
		// 传空对象 {} 表示清除限制（恢复全部允许）
		if encoded == "{}" {
			encoded = ""
		}
		allowedQualitiesJSON = &encoded
	}

	if body.CoverFromEntryID != nil && body.CoverFileID != nil {
		writeProblem(w, http.StatusUnprocessableEntity, "封面设置失败", "请只指定一种封面来源")
		return
	}
	// 封面：取用另一个可见条目的封面（不复制文件，直接复用同一份，引用计数 +1）
	if body.CoverFromEntryID != nil {
		if err := s.adoptCoverFromEntry(r, id, *body.CoverFromEntryID, userFrom(r)); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "封面设置失败", err.Error())
			return
		}
	}

	// 封面：替换成指定图片（空字符串表示移除）。大、中、小图都按 sha256 去重入库。
	if body.CoverFileID != nil {
		if err := s.replaceCover(r, id, current.OwnerID, *body.CoverFileID); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "封面更新失败", err.Error())
			return
		}
	}

	// 歌词：替换为该歌词文件（空字符串表示解除）
	if body.LyricsID != nil {
		if *body.LyricsID == "" {
			if err := s.replaceLyrics(r, id, ""); err != nil {
				writeProblem(w, http.StatusInternalServerError, "解除歌词失败", err.Error())
				return
			}
		} else {
			lyric, err := s.store.GetLyric(r.Context(), *body.LyricsID)
			if errors.Is(err, store.ErrNotFound) {
				writeProblem(w, http.StatusUnprocessableEntity, "歌词不存在", "")
				return
			}
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "查询歌词失败", err.Error())
				return
			}
			if lyric.OwnerID != user.ID && lyric.Visibility != "public" && user.Role != "admin" {
				writeProblem(w, http.StatusForbidden, "无权限", "只能使用自己的歌词或公开歌词")
				return
			}
			if err := s.replaceLyrics(r, id, lyric.FileID); err != nil {
				writeProblem(w, http.StatusInternalServerError, "设置歌词失败", err.Error())
				return
			}
		}
	}

	// 歌曲 ↔ MV 关联
	if body.LinkedEntryID != nil {
		if *body.LinkedEntryID == "" {
			if current.Kind == "song" {
				// 单歌曲多 MV：清空全部挂载
				if err := s.store.SetSongMVs(r.Context(), id, nil); err != nil {
					writeProblem(w, http.StatusInternalServerError, "解除关联失败", err.Error())
					return
				}
			} else if current.Kind == "mv" {
				// MV 解除与所有歌曲的挂载（一张 MV 只归属一首歌）
				songs, err := s.store.SongIDsForMV(r.Context(), id)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "解除关联失败", err.Error())
					return
				}
				for _, songID := range songs {
					if err := s.store.UnlinkEntryMV(r.Context(), songID, id); err != nil {
						writeProblem(w, http.StatusInternalServerError, "解除关联失败", err.Error())
						return
					}
				}
			}
		} else {
			target, err := s.store.GetEntry(r.Context(), *body.LinkedEntryID)
			if errors.Is(err, store.ErrNotFound) {
				writeProblem(w, http.StatusUnprocessableEntity, "目标条目不存在", "")
				return
			}
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
				return
			}
			if current.Kind == target.Kind || (current.Kind != "mv" && current.Kind != "song") {
				writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "只能在歌曲与 MV 之间建立关联")
				return
			}
			if current.Kind == "song" {
				// 旧接口语义：覆盖式设置（只有这一首 MV）
				if err := s.store.SetSongMVs(r.Context(), current.ID, []string{target.ID}); err != nil {
					writeProblem(w, http.StatusInternalServerError, "建立关联失败", err.Error())
					return
				}
			} else {
				// MV → 歌曲：先把这张 MV 从其它歌曲上摘掉，再挂到目标歌曲
				songs, err := s.store.SongIDsForMV(r.Context(), current.ID)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "建立关联失败", err.Error())
					return
				}
				for _, songID := range songs {
					if songID == target.ID {
						continue
					}
					_ = s.store.UnlinkEntryMV(r.Context(), songID, current.ID)
				}
				if err := s.store.LinkEntryMV(r.Context(), target.ID, current.ID); err != nil {
					writeProblem(w, http.StatusInternalServerError, "建立关联失败", err.Error())
					return
				}
			}
		}
	}

	updated, err := s.store.UpdateEntry(r.Context(), id, store.EntryPatch{
		OwnerID: body.OwnerID,
		Title:   body.Title, Artist: body.Artist, Album: body.Album, Genre: body.Genre,
		Description: body.Description, AdminNote: body.AdminNote, Visibility: body.Visibility,
		Downloadable:     body.Downloadable,
		AllowedQualities: allowedQualitiesJSON,
		TrackNo:          body.TrackNo, ReleaseYear: body.ReleaseYear,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	detail := map[string]any{}
	if body.OwnerID != nil {
		detail["owner_from"] = current.OwnerID
		detail["owner_to"] = *body.OwnerID
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.update", "media_entry", id, detail, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	id := r.PathValue("id")
	current, err := s.store.GetEntry(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if current.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能删除自己的条目")
		return
	}
	if err := s.store.DeleteEntry(r.Context(), id); err != nil {
		writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.delete", "media_entry", id,
		map[string]any{"title": current.Title}, clientIP(r), r.UserAgent())
	w.WriteHeader(http.StatusNoContent)
}

// handleBatchDeleteEntries 批量删除条目（每个条目单独校验归属：所有者或管理员）。
// 返回成功数量与逐个失败原因，方便前端提示哪些被跳过。
func (s *Server) handleBatchDeleteEntries(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if len(body.IDs) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "ids 不能为空")
		return
	}
	if len(body.IDs) > 200 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多删除 200 条")
		return
	}

	deleted := 0
	type skippedItem struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	skipped := make([]skippedItem, 0)

	for _, id := range body.IDs {
		entry, err := s.store.GetEntry(r.Context(), id)
		if err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "条目不存在"})
			continue
		}
		if entry.OwnerID != user.ID && user.Role != "admin" {
			skipped = append(skipped, skippedItem{ID: id, Reason: "无权限"})
			continue
		}
		if err := s.store.DeleteEntry(r.Context(), id); err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "删除失败"})
			continue
		}
		deleted++
		s.store.InsertAudit(r.Context(), user.ID, "media.delete", "media_entry", id,
			map[string]any{"title": entry.Title, "batch": true}, clientIP(r), r.UserAgent())
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": deleted, "skipped": skipped, "total": len(body.IDs),
	})
}

// handleBatchUpdateEntries 批量设置可见性与是否允许下载（owner 或管理员）。
func (s *Server) handleBatchUpdateEntries(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		IDs          []string `json:"ids"`
		Visibility   *string  `json:"visibility"`
		Downloadable *bool    `json:"downloadable"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if len(body.IDs) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "ids 不能为空")
		return
	}
	if len(body.IDs) > 200 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多修改 200 条")
		return
	}
	if body.Visibility == nil && body.Downloadable == nil {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 与 downloadable 至少提供一个")
		return
	}
	if body.Visibility != nil && *body.Visibility != "private" && *body.Visibility != "shared" && *body.Visibility != "global" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 取值不合法")
		return
	}

	type skippedItem struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	updated := 0
	skipped := make([]skippedItem, 0)

	patch := store.EntryPatch{Visibility: body.Visibility, Downloadable: body.Downloadable}
	for _, id := range body.IDs {
		entry, err := s.store.GetEntry(r.Context(), id)
		if err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "条目不存在"})
			continue
		}
		if entry.OwnerID != user.ID && user.Role != "admin" {
			skipped = append(skipped, skippedItem{ID: id, Reason: "无权限"})
			continue
		}
		// admin_note 等其它字段不在此接口的修改范围内
		if _, err := s.store.UpdateEntry(r.Context(), id, patch); err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "更新失败"})
			continue
		}
		updated++
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.batch_update", "media_entry", "",
		map[string]any{"ids": len(body.IDs), "updated": updated, "visibility": body.Visibility, "downloadable": body.Downloadable},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{
		"updated": updated, "skipped": skipped, "total": len(body.IDs),
	})
}
