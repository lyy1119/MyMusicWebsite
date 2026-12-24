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
	// Original 表示用户选的是原声或原画。
	Original bool `json:"original"`
	// 内部保留对应关联，确保菜单、文件名与下载内容一致。不会序列化。
	relation *store.Relation
}

func downloadOptions(e store.Entry) []downloadOption {
	options := make([]downloadOption, 0, 8)
	add := func(kind, q, label string, r *store.Relation) {
		if r == nil || r.File.ID == "" {
			return
		}
		f := r.File
		options = append(options, downloadOption{
			Quality: q, Kind: kind, Label: label, Original: q == "original",
			MimeType: normalizeServeMIME(f.MimeType), SizeBytes: f.SizeBytes,
			Ext:      strings.TrimPrefix(strings.ToLower(filepath.Ext(f.StoragePath)), "."),
			relation: r,
		})
	}
	for _, q := range audioQualities {
		add("audio", q, audioQualityLabels[q], exactAudioRelation(e, q))
	}
	for _, v := range []struct{ q, label string }{
		{"high", "高清 1080p"}, {"medium", "标清 720p"}, {"original", "原始视频"}, {"fluent", "流畅 480p"},
	} {
		for i := range e.Relations {
			r := &e.Relations[i]
			if r.Role != "audio" && relationQualityKey(r) == v.q {
				add("video", v.q, v.label, r)
				break
			}
		}
	}
	return options
}

// 旧链接没有 kind 时沿用视频优先。显式下载必须精确命中，禁止跨类型或跨档替换。
func pickDownloadOption(e store.Entry, kind, q string, owner bool) (downloadOption, bool) {
	options := downloadOptions(e)
	for _, k := range []string{"video", "audio"} {
		if kind != "" && kind != k {
			continue
		}
		for _, o := range options {
			if o.Kind != k || (q != "" && o.Quality != q) {
				continue
			}
			if q == "" && !owner && !entryAllowsQuality(e, k, o.Quality) {
				continue
			}
			return o, true
		}
	}
	return downloadOption{}, false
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

	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind != "" && kind != "audio" && kind != "video" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "kind 只能是 audio 或 video")
		return
	}
	quality := strings.TrimSpace(r.URL.Query().Get("quality"))
	if quality == "low" && kind != "audio" {
		quality = "fluent"
	}
	opt, ok := pickDownloadOption(e, kind, quality, isOwner)
	if !ok {
		writeProblem(w, http.StatusNotFound, "码率不可用", "该码率没有对应文件")
		return
	}
	if !isOwner && !entryAllowsQuality(e, opt.Kind, opt.Quality) {
		writeProblem(w, http.StatusForbidden, "该码率已关闭", "上传者未开放这个码率的文件")
		return
	}
	rel := opt.relation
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

	name := downloadFilename(e, opt)

	w.Header().Set("Content-Type", normalizeServeMIME(rel.File.MimeType))
	w.Header().Set("Content-Disposition", contentDisposition(name))
	w.Header().Set("Content-Length", strconv.FormatInt(stat.Size(), 10))
	w.Header().Set("Cache-Control", "private, max-age=0")
	http.ServeContent(w, r, filepath.Base(absPath), stat.ModTime(), f)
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
