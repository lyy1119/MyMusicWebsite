package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 音频与视频都有 fluent，客户端必须按类型和档位共同选路。
func streamVariant(r store.Relation) string {
	if r.Source != "transcoded" {
		return ""
	}
	switch r.Role {
	case "audio":
		q := relationQualityKey(&r)
		if q != "" && q != "original" {
			return "audio:" + q
		}
	case "video_web", "video_web_720", "video_web_low":
		return "video:" + relationQualityKey(&r)
	}
	return ""
}

func (s *Server) packageStream(ctx context.Context, p transcodePayload) error {
	entry, err := s.store.GetEntry(ctx, p.EntryID)
	if err != nil {
		return err
	}
	var file store.File
	var bitrate string
	for _, r := range entry.Relations {
		if r.File.ID == p.FileID && streamVariant(r) != "" {
			file = r.File
			bitrate = transcodeTargets[tierVariant[relationQualityKey(&r)]].bitrate
			break
		}
	}
	if file.ID == "" || entry.DeletedAt != nil {
		return errors.New("待封装副本已失效")
	}
	src, err := s.absMediaPath(file.StoragePath)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(s.uploadTmp, "hls-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	codec := derefStr(file.Codec)
	if codec == "" && isFlacSource(file) {
		codec = "flac"
	}
	if err := media.PackageHLS(ctx, src, tmp, file.Kind, codec, bitrate); err != nil {
		return err
	}
	manifest := filepath.Join(tmp, "index.m3u8")
	raw, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	if !strings.Contains(string(raw), "#EXT-X-BYTERANGE:") || !strings.Contains(string(raw), "#EXT-X-ENDLIST") {
		return errors.New("HLS 清单不完整")
	}
	owner := entry.OwnerID
	segments, err := s.registerGeneratedPathCtx(ctx, owner, "media.m4s", filepath.Join(tmp, "media.m4s"), file.Kind+"/mp4", "other")
	if err != nil {
		return err
	}
	index, err := s.registerGeneratedPathCtx(ctx, owner, "index.m3u8", manifest, "application/vnd.apple.mpegurl", "other")
	if err != nil {
		return err
	}
	return s.store.PublishStream(ctx, p.EntryID, file.ID, segments.ID, index.ID)
}

// 清单和每次字节范围请求都从当前条目重新判权。URL 中的版本号不授予文件访问权。
func (s *Server) handleHLS(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if err != nil || e.DeletedAt != nil {
		http.NotFound(w, r)
		return
	}
	kind, q := r.PathValue("kind"), r.PathValue("quality")
	if s.checkEntryVisible(r.Context(), userFrom(r), e) != nil || q == "original" || !entryAllowsQuality(e, kind, q) {
		writeProblem(w, 403, "没有播放权限", "")
		return
	}
	for _, rel := range e.Relations {
		if rel.StreamID == "" || rel.StreamID != r.PathValue("version") || streamVariant(rel) != kind+":"+q {
			continue
		}
		index, data, err := s.store.StreamPaths(r.Context(), rel.File.ID, rel.StreamID)
		if err != nil {
			break
		}
		var path, mime string
		switch r.PathValue("asset") {
		case "index.m3u8":
			path, mime = index, "application/vnd.apple.mpegurl"
		case "media.m4s":
			path, mime = data, kind+"/mp4"
		default:
			http.NotFound(w, r)
			return
		}
		abs, err := s.absMediaPath(path)
		if err != nil {
			break
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", mime)
		http.ServeFile(w, r, abs)
		return
	}
	http.NotFound(w, r)
}

// 仅操作选中的条目。已有播放副本只封装；仅有原声的历史歌曲先补播放阶梯。
func (s *Server) handleGenerateHLS(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 500 {
		writeProblem(w, 422, "请选择 1 至 500 个条目", "")
		return
	}
	if !media.FFmpegAvailable() {
		writeProblem(w, 503, "未安装 FFmpeg", "")
		return
	}
	seen := make(map[string]bool)
	queued, entries := 0, 0
	for _, id := range body.IDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		e, err := s.store.GetEntry(r.Context(), id)
		if err != nil || e.DeletedAt != nil {
			continue
		}
		before := queued
		for _, rel := range e.Relations {
			if streamVariant(rel) == "" {
				continue
			}
			queued += s.enqueueTranscodeForce(r.Context(), id, rel.File.ID, true, "hls")
		}
		if before == queued {
			if src := findSourceAudioRelation(e); src != nil {
				queued += s.enqueueAudioLadder(r.Context(), id, src.File.ID, inferQualityOf(src.File), false)
			} else if e.Kind == "mv" {
				for _, rel := range e.Relations {
					if rel.Role == "video" {
						queued += s.enqueueTranscodeForce(r.Context(), id, rel.File.ID, false, "video_web", "video_web_720", "video_web_low")
						break
					}
				}
			}
		}
		if queued > before {
			entries++
		}
	}
	result := map[string]int{"entries": entries, "queued": queued}
	s.store.InsertAudit(r.Context(), userFrom(r).ID, "maintenance.hls", "media_entry", "", result, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, result)
}
