package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// handleEntryStream 支持 Range 的音视频播放；quality 缺省优先网页兼容副本。
func (s *Server) handleEntryStream(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "读取播放设置失败", "")
		return
	}
	if err := entryVisible(userFrom(r), e, allowGuest(settings)); err != nil {
		writeProblem(w, http.StatusForbidden, "无法播放", err.Error())
		return
	}
	wantKind := firstNonEmpty(r.URL.Query().Get("kind"), "audio")
	if wantKind != "audio" && wantKind != "video" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "kind 只能是 audio 或 video")
		return
	}
	wantQuality := normalizeQuality(wantKind, r.URL.Query().Get("quality"))

	// 上传者可以关掉某些画质：这里严格校验，绕不过去（直接改 URL 也一样）
	if wantQuality != "" && !entryAllowsQuality(e, wantKind, wantQuality) {
		writeProblem(w, http.StatusForbidden, "该画质已关闭",
			"上传者未开放这个画质，请换一档播放")
		return
	}
	restricted := kindRestricted(e, wantKind)

	// 视频选路：quality=fluent 取低码率网页版；其余优先网页通用版，最后回退原始文件
	roleWanted := "video"
	if wantKind == "video" {
		prefer := []string{"video_web", "video"}
		switch wantQuality {
		case "fluent", "low":
			prefer = []string{"video_web_low", "video_web_720", "video_web", "video"}
		case "medium", "720":
			prefer = []string{"video_web_720", "video_web", "video"}
		case "original":
			prefer = []string{"video"}
		}
		foundRole := false
		for _, role := range prefer {
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role != role {
					continue
				}
				// 「自动」档位也要遵守白名单：被关掉的档位直接跳过
				if restricted && !entryAllowsQuality(e, "video", relationQualityKey(rel)) {
					continue
				}
				roleWanted = role
				foundRole = true
				break
			}
			if foundRole {
				break
			}
		}
		if !foundRole {
			if restricted {
				writeProblem(w, http.StatusForbidden, "该画质已关闭",
					"上传者未开放任何可播放的清晰度")
				return
			}
			writeProblem(w, http.StatusNotFound, "没有可播放的视频文件", "")
			return
		}
	}

	// 音频：没指定音质时优先返回转码后的网页兜底版本（Chrome 对 24bit/96k FLAC 支持不稳），
	// 指定了 quality 才按用户要求取对应档位（比如 Firefox 想要原始无损）。
	if wantKind == "audio" && wantQuality == "" {
		// 默认优先 AAC 高品质（兼容性最好），其次 Ogg 无损、标准、流畅，最后任意转码产物
		preferred := []string{"hq", "lossless_ogg", "standard", "fluent"}
		var webFallback *store.Relation
		for _, want := range preferred {
			// 被上传者关掉的档位不能作为「自动」的兜底
			if restricted && !entryAllowsQuality(e, "audio", want) {
				continue
			}
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role == "audio" && rel.Source == "transcoded" && derefStr(rel.Quality) == want {
					webFallback = rel
					break
				}
			}
			if webFallback != nil {
				break
			}
		}
		if webFallback == nil {
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role != "audio" || rel.Source != "transcoded" {
					continue
				}
				if restricted && !entryAllowsQuality(e, "audio", relationQualityKey(rel)) {
					continue
				}
				webFallback = rel
				break
			}
		}
		if webFallback != nil {
			s.serveRelation(w, r, webFallback, settings)
			return
		}
	}

	var chosen *store.Relation
	if wantKind == "audio" && wantQuality != "" {
		// 音频指定档位：精确匹配优先（同档既有原声又有转码产物时给转码产物）；
		// 没有该档位则回退到可用最高档，「原声」不参与默认选路。
		chosen = pickAudioRelation(e, wantQuality, restricted)
	} else {
		var fallback *store.Relation
		for i := range e.Relations {
			rel := &e.Relations[i]
			if wantKind == "audio" && rel.Role != "audio" {
				continue
			}
			if wantKind == "video" && rel.Role != roleWanted {
				continue
			}
			if restricted && !entryAllowsQuality(e, wantKind, relationQualityKey(rel)) {
				continue
			}
			if rel.Quality != nil && wantQuality != "" && *rel.Quality == wantQuality {
				chosen = rel
				break
			}
			if wantQuality == "" && rel.IsPrimary && chosen == nil {
				chosen = rel
			}
			if fallback == nil {
				fallback = rel
			}
		}
		if chosen == nil {
			chosen = fallback
		}
	}
	if chosen == nil {
		writeProblem(w, http.StatusNotFound, "没有可播放的文件", "")
		return
	}

	s.serveRelation(w, r, chosen, settings)
}

// serveRelation 以 Range 方式输出关联文件。
func (s *Server) serveRelation(w http.ResponseWriter, r *http.Request, rel *store.Relation, settings map[string]any) {
	path, err := s.absMediaPath(rel.File.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "文件路径异常", err.Error())
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "文件已丢失", "")
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "读取失败", err.Error())
		return
	}
	w.Header().Set("Content-Type", normalizeServeMIME(rel.File.MimeType))
	if rel.Quality != nil {
		w.Header().Set("X-Quality-Used", *rel.Quality)
	}
	policy := streamPolicy(settings, rel.File, stat.Size())
	content := s.streams.Wrap(r.Context(), streamKey(r, rel.File.ID), policy, f)
	http.ServeContent(w, r, filepath.Base(path), stat.ModTime(), content)
}

// videoQualityLabel 把视频高度映射成前端展示用的画质标记。
func videoQualityLabel(height int64) any {
	switch {
	case height >= 2160:
		return "2160p"
	case height >= 1440:
		return "1440p"
	case height >= 1080:
		return "1080p"
	case height >= 720:
		return "720p"
	case height >= 480:
		return "480p"
	case height > 0:
		return fmt.Sprintf("%dp", height)
	default:
		return nil
	}
}

// videoFilePlayable 判断一个文件能否被浏览器直接播放（H.264 + MP4 容器）。
func videoFilePlayable(f store.File) bool {
	if !strings.EqualFold(derefStr(f.Codec), "h264") {
		return false
	}
	return strings.Contains(strings.ToLower(f.MimeType), "mp4")
}

// normalizeServeMIME 统一修正历史/不同系统探测出来的 MIME，
// 避免 Chrome 因为 audio/x-flac 这类写法拒绝播放。
func normalizeServeMIME(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "audio/x-flac", "audio/flac", "application/x-flac":
		return "audio/flac"
	case "audio/x-m4a", "audio/m4a", "audio/mp4a-latm":
		return "audio/mp4"
	case "audio/x-ogg", "audio/opus", "application/ogg":
		return "audio/ogg"
	case "audio/x-wav", "audio/wave", "audio/vnd.wave":
		return "audio/wav"
	case "audio/x-mp3", "audio/mp3", "audio/mpeg3":
		return "audio/mpeg"
	default:
		return mimeType
	}
}

// guestAccessEnabled 读取「是否允许游客访问」设置（默认允许）。
func (s *Server) guestAccessEnabled(ctx context.Context) bool {
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return true
	}
	return allowGuest(settings)
}

func allowGuest(settings map[string]any) bool {
	if v, ok := settings["guest_access_enabled"].(bool); ok {
		return v
	}
	// 兼容存成数字/字符串的情况
	if v, ok := settings["guest_access_enabled"].(float64); ok {
		return v != 0
	}
	return true
}

// checkEntryVisible 判断某次访问能否读到该条目：
//   - 管理员 / 所有者：总是可以
//   - 已登录：shared、global 可见
//   - 游客：仅 global，且站点需开启游客访问
func (s *Server) checkEntryVisible(ctx context.Context, user *store.User, entry store.Entry) error {
	return entryVisible(user, entry, user != nil || s.guestAccessEnabled(ctx))
}

func entryVisible(user *store.User, entry store.Entry, guestAllowed bool) error {
	if user != nil {
		if user.Role == "admin" || entry.OwnerID == user.ID {
			return nil
		}
		if entry.Visibility == "shared" || entry.Visibility == "global" {
			return nil
		}
		return errors.New("该条目不可见")
	}
	if !guestAllowed {
		return errors.New("站点未开启游客访问")
	}
	if entry.Visibility == "global" {
		return nil
	}
	return errors.New("该内容需要登录后查看")
}
