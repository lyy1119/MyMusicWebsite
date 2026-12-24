package api

import (
	"errors"
	"net/http"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// handleReplaceSource 换源：把条目当前的源文件换成刚上传的文件（owner 或管理员）。
// 只替换源文件索引（source='replaced'，标记为原声）；旧的转码产物保留；
// **不排队任何转码任务**，与全局「自动转码」开关无关。
func (s *Server) handleReplaceSource(w http.ResponseWriter, r *http.Request) {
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
		writeProblem(w, http.StatusForbidden, "无权限", "只能替换自己条目的源文件")
		return
	}
	var body struct {
		FileID string `json:"file_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	file, ok := s.ownedFile(w, r, body.FileID)
	if !ok {
		return
	}
	role := "audio"
	wantKind := "audio"
	if entry.Kind == "mv" {
		role = "video"
		wantKind = "video"
	}
	if file.Kind != wantKind {
		writeProblem(w, http.StatusUnprocessableEntity, "文件类型不符",
			map[bool]string{true: "MV 只能用视频文件替换源", false: "歌曲只能用音频文件替换源"}[entry.Kind == "mv"])
		return
	}

	var quality *string
	original := false
	if role == "audio" {
		// 换源上传的文件只标记为「原声」：档位仍按码率推断，但原声标记恒为真
		tier, _ := inferTierOf(file)
		quality = &tier
		original = true
	}
	if err := s.store.ReplaceSourceRelation(r.Context(), entry.ID, role, file.ID, quality, original); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeProblem(w, http.StatusUnprocessableEntity, "无法替换", "该条目没有可替换的源文件关联")
		case errors.Is(err, store.ErrConflict):
			writeProblem(w, http.StatusUnprocessableEntity, "无需替换", "新上传的文件与当前源文件相同")
		default:
			writeProblem(w, http.StatusInternalServerError, "替换失败", err.Error())
		}
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.replace_source", "media_entry", entry.ID,
		map[string]any{"file_id": file.ID, "role": role}, clientIP(r), r.UserAgent())
	// 换源后按新源文件重新计算响度增益（与转码无关，后台执行）
	s.scheduleGainForSource(entry.ID, file.ID)
	updated, err := s.store.GetEntry(r.Context(), entry.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// handleRegenerateTranscode 手动触发单个条目重新转码（owner 或管理员）。
// 视频：重转三档清晰度；音频：按源文件档位和编码重建播放副本。原始文件不动。
func (s *Server) handleRegenerateTranscode(w http.ResponseWriter, r *http.Request) {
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
		writeProblem(w, http.StatusForbidden, "无权限", "只能重新转码自己的条目")
		return
	}

	var video, audio *store.File
	for i := range entry.Relations {
		rel := &entry.Relations[i]
		switch rel.Role {
		case "video":
			video = &rel.File
		case "audio":
			// 原始音频（上传 / 抽出的音轨）；转码产物不算
			if rel.Source != "transcoded" && audio == nil {
				audio = &rel.File
			}
		}
	}

	queued := 0
	if video != nil {
		s.enqueueTranscodeForce(r.Context(), entry.ID, video.ID, true,
			"video_web", "video_web_720", "video_web_low")
		queued += 3
	}
	if audio != nil {
		// 手动重转：先删掉现有转码产物，按新规则重新判定源档位，再按阶梯转码
		sourceRel := findSourceAudioRelation(entry)
		tier, original := inferTierOf(*audio)
		if sourceRel != nil {
			if _, err := s.store.DeleteTranscodedAudioRelations(r.Context(), entry.ID); err != nil {
				s.log.Warn("清理旧转码音频失败", "entry", entry.ID, "err", err)
			}
			if err := s.store.UpdateRelationQuality(r.Context(), sourceRel.ID, tier, original); err != nil {
				s.log.Warn("更新源音频档位失败", "entry", entry.ID, "err", err)
			}
		}
		queued += s.enqueueAudioLadder(r.Context(), entry.ID, audio.ID, tier, true, isFlacSource(*audio))
	}
	if queued == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "无法转码", "该条目没有可转码的音视频关联")
		return
	}

	s.store.InsertAudit(r.Context(), user.ID, "media.retranscode", "media_entry", entry.ID,
		map[string]any{"queued": queued}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued})
}

// autoTranscodeEnabled 读取「自动转码」设置（缺省开启）。
func (s *Server) autoTranscodeEnabled(r *http.Request) bool {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		return true
	}
	if v, ok := settings["auto_transcode"].(bool); ok {
		return v
	}
	return true
}

// findSourceAudioRelation 找出条目的原始音频关联（上传或从视频抽出的音轨）。
func findSourceAudioRelation(e store.Entry) *store.Relation {
	for i := range e.Relations {
		rel := &e.Relations[i]
		if rel.Role == "audio" && rel.Source != "transcoded" {
			return rel
		}
	}
	return nil
}
