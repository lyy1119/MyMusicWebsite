package api

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 下载相关：
//   - 每个条目可在「我的条目 → 编辑」里开启 downloadable，或由管理员开启
//   - 开启后详情页会列出所有可下载的码率（download_options），点击走 /download 接口
//   - 下载与播放共用同一套可见性判定；关闭下载时只有所有者/管理员能下

// audioQualityLabels 是音频档位的中文名，与前端展示保持一致。
var audioQualityLabels = map[string]string{
	"hires":        "Hi-Res",
	"lossless":     "无损",
	"lossless_ogg": "无损 Ogg",
	"hq":           "高品质",
	"standard":     "标准",
	"fluent":       "流畅",
	"original":     "原声",
}

// downloadOption 是给前端渲染下载列表用的结构。
type downloadOption struct {
	// Quality 传给 /download?quality= 的值
	Quality string `json:"quality"`
	Label   string `json:"label"`
	// Kind 区分音频/视频，前端据此显示图标
	Kind      string `json:"kind"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	Ext       string `json:"ext"`
	// Original 该文件就是上传的原文件（原声）：码率没落在任何档位区间时取相邻更低档
	Original bool `json:"original"`
}

// downloadOptions 列出该条目可下载的文件（音频各档位 + 视频各档位 + 原始文件）。
func downloadOptions(e store.Entry) []downloadOption {
	options := make([]downloadOption, 0, 7)
	seen := make(map[string]bool)

	add := func(quality, label, kind string, file store.File) {
		if quality == "" || file.ID == "" || seen[quality] {
			return
		}
		seen[quality] = true
		options = append(options, downloadOption{
			Quality:   quality,
			Label:     label,
			Kind:      kind,
			MimeType:  normalizeServeMIME(file.MimeType),
			SizeBytes: file.SizeBytes,
			Ext:       strings.TrimPrefix(strings.ToLower(filepath.Ext(file.StoragePath)), "."),
		})
	}

	// 先收集音频关联：同一档位可能同时有「原声」和「转码产物」（如 Hi-Res 源），
	// 这时档位条目用转码产物，原声文件再单独列一条 quality=original。
	audioByTier := map[string][]store.Relation{}
	for _, rel := range e.Relations {
		if rel.Role == "audio" {
			audioByTier[derefStr(rel.Quality)] = append(audioByTier[derefStr(rel.Quality)], rel)
		}
	}
	for _, q := range audioQualities {
		rels := audioByTier[q]
		if len(rels) == 0 {
			continue
		}
		// 优先取转码产物（非原声），否则取原声/其它
		pick := rels[0]
		for _, r := range rels {
			if r.Source == "transcoded" {
				pick = r
				break
			}
		}
		label := audioQualityLabels[q]
		if label == "" {
			label = q
		}
		explicitOriginal := pick.OriginalQuality
		if explicitOriginal {
			label += "（原声）"
		}
		add(q, label, "audio", pick.File)
		// 同档位还有另一条（原声 + 转码并存）时，原声另外列一条
		if len(rels) > 1 {
			for _, r := range rels {
				if r.ID != pick.ID {
					add("original", audioQualityLabels["original"], "audio", r.File)
				}
			}
		} else if pick.Source != "transcoded" && q != "" {
			// 单条且就是源文件：允许用 quality=original 下载它（pickDownloadRelation 支持）
			_ = pick
		}
	}

	for _, rel := range e.Relations {
		switch rel.Role {
		case "audio":
			continue
		case "video":
			add("original", "原始视频", "video", rel.File)
		case "video_web":
			add("high", "高清 1080p", "video", rel.File)
		case "video_web_720":
			add("medium", "标清 720p", "video", rel.File)
		case "video_web_low":
			add("fluent", "流畅 480p", "video", rel.File)
		}
	}
	return options
}

// pickDownloadRelation 按 quality 选出关联；quality 为空时按「最佳画质/最高音质」挑选。
func pickDownloadRelation(e store.Entry, quality string) (*store.Relation, bool) {
	// 视频档位名 → 关联角色
	videoRole := map[string]string{
		"original": "video",
		"high":     "video_web",
		"medium":   "video_web_720",
		"fluent":   "video_web_low",
		"low":      "video_web_low",
	}

	// 先按视频档位找；找不到再继续按音频匹配（"original" 对音频同样有意义）
	if role, isVideo := videoRole[quality]; isVideo && quality != "" {
		for i := range e.Relations {
			if e.Relations[i].Role == role {
				return &e.Relations[i], true
			}
		}
	}

	if quality != "" {
		for i := range e.Relations {
			rel := &e.Relations[i]
			if rel.Role == "audio" && rel.Quality != nil && *rel.Quality == quality {
				return rel, true
			}
		}
		// original：没有同名档位时退回「上传的原始文件」（source=upload / 主关联 / 任意音轨）
		if quality == "original" {
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role == "audio" && (rel.Source == "upload" || rel.IsPrimary) {
					return rel, true
				}
			}
			for i := range e.Relations {
				if e.Relations[i].Role == "audio" {
					return &e.Relations[i], true
				}
			}
		}
		return nil, false
	}

	// 未指定：视频优先网页通用版，音频优先无损/高品质
	for _, role := range []string{"video_web", "video_web_720", "video"} {
		for i := range e.Relations {
			if e.Relations[i].Role == role {
				return &e.Relations[i], true
			}
		}
	}
	for _, q := range []string{"lossless", "hires", "lossless_ogg", "hq", "fluent"} {
		for i := range e.Relations {
			rel := &e.Relations[i]
			if rel.Role == "audio" && rel.Quality != nil && *rel.Quality == q {
				return rel, true
			}
		}
	}
	for i := range e.Relations {
		if e.Relations[i].Role == "audio" {
			return &e.Relations[i], true
		}
	}
	return nil, false
}

// downloadFilename 生成「曲名 - 作者 [档位].ext」形式的文件名。
func downloadFilename(e store.Entry, opt downloadOption) string {
	base := e.Title
	if e.Artist != nil && strings.TrimSpace(*e.Artist) != "" {
		base += " - " + strings.TrimSpace(*e.Artist)
	}
	// 档位只对音频有意义，视频用清晰度标签
	if opt.Label != "" && opt.Label != "原始文件" {
		base += " [" + opt.Label + "]"
	}
	ext := opt.Ext
	if ext == "" {
		ext = "bin"
	}
	return base + "." + ext
}

// handleEntryDownload 按码率下载条目文件。
func (s *Server) handleEntryDownload(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && e.DeletedAt != nil) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}

	user := userFrom(r)
	isOwner := user != nil && (user.ID == e.OwnerID || user.Role == "admin")
	if !e.Downloadable && !isOwner {
		writeProblem(w, http.StatusForbidden, "未开放下载", "上传者没有开放这个条目的下载")
		return
	}
	if err := s.checkEntryVisible(r.Context(), user, e); err != nil {
		status := http.StatusForbidden
		if user == nil {
			status = http.StatusUnauthorized
		}
		writeProblem(w, status, "无法下载", err.Error())
		return
	}

	quality := strings.TrimSpace(r.URL.Query().Get("quality"))
	rel, ok := pickDownloadRelation(e, quality)
	if !ok {
		writeProblem(w, http.StatusNotFound, "码率不可用", "该码率没有对应文件")
		return
	}
	// 画质白名单同样适用于下载，但**上传者本人与管理员不受限**：
	// 白名单是给其他访问者看的限制，不应该限制自己拿自己的文件。
	dlKind := "audio"
	if rel.Role != "audio" {
		dlKind = "video"
	}
	if !isOwner && !entryAllowsQuality(e, dlKind, relationQualityKey(rel)) {
		writeProblem(w, http.StatusForbidden, "该码率已关闭",
			"上传者未开放这个码率的文件")
		return
	}

	absPath, err := s.absMediaPath(rel.File.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "文件路径异常", err.Error())
		return
	}
	f, err := os.Open(absPath)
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

	opt := downloadOption{
		Quality: quality,
		Kind:    "audio",
		Ext:     strings.TrimPrefix(strings.ToLower(filepath.Ext(absPath)), "."),
	}
	if rel.Quality != nil {
		opt.Label = audioQualityLabels[*rel.Quality]
	}
	if rel.Role != "audio" {
		opt.Kind = "video"
		opt.Label = findOptionLabel(e, quality)
	}
	name := downloadFilename(e, opt)

	w.Header().Set("Content-Type", normalizeServeMIME(rel.File.MimeType))
	w.Header().Set("Content-Disposition", contentDisposition(name))
	w.Header().Set("Content-Length", strconv.FormatInt(stat.Size(), 10))
	w.Header().Set("Cache-Control", "private, max-age=0")
	http.ServeContent(w, r, filepath.Base(absPath), stat.ModTime(), f)
}

// findOptionLabel 从 options 里找出该 quality 的展示名（视频用）。
func findOptionLabel(e store.Entry, quality string) string {
	for _, opt := range downloadOptions(e) {
		if opt.Quality == quality {
			return opt.Label
		}
	}
	return ""
}

// contentDisposition 同时给出 ASCII 回退名与 RFC 5987 的 UTF-8 文件名。
func contentDisposition(name string) string {
	ascii := make([]rune, 0, len(name))
	for _, r := range name {
		if r < 128 && r != '"' && r != '\\' {
			ascii = append(ascii, r)
		} else {
			ascii = append(ascii, '_')
		}
	}
	return `attachment; filename="` + string(ascii) + `"; filename*=UTF-8''` + url.PathEscape(name)
}
