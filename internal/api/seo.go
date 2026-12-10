package api

import (
	"html"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 单页应用在服务端渲染出来的元数据：爬虫（不执行 JS）只能看到 index.html 里的内容，
// 因此条目详情页与播放页的标题/封面/作者等由这里按路由注入。

var (
	titleRe = regexp.MustCompile(`(?is)<title>.*?</title>`)
	descRe  = regexp.MustCompile(`(?is)<meta\s+name="description"[^>]*>`)
	seoMark = "<!--seo-->"
)

// entryMetaPaths 匹配需要注入条目元数据的路由（前端路由，非 API）。
var (
	entryDetailRe = regexp.MustCompile(`^/entry/([0-9a-zA-Z_-]{1,64})$`)
	entryPlayRe   = regexp.MustCompile(`^/play/([0-9a-zA-Z_-]{1,64})$`)
)

// seoMetadata 描述一次注入所需的全部字段。
type seoMetadata struct {
	Title       string
	Description string
	Canonical   string
	ImageURL    string
	ImageSmall  string
	Kind        string // song / mv
	Artist      string
	Album       string
	DurationSec int64
}

// serveIndex 返回 index.html；如果当前路由是条目详情/播放页且条目对游客可见，
// 就把标题、描述、Open Graph、Twitter Card 与 JSON-LD 注入进去。
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request, index string) {
	raw, err := os.ReadFile(index)
	if err != nil {
		http.ServeFile(w, r, index)
		return
	}

	page := string(raw)
	meta, ok := s.metadataForPath(r, r.URL.Path)
	if ok {
		page = injectMetadata(page, meta)
		// 内容按条目变化，缓存一会儿即可；避免爬虫反复打到数据库
		w.Header().Set("Cache-Control", "public, max-age=60")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, page)
}

// metadataForPath 为条目详情页与播放页生成元数据。
//
// 这里不按可见性过滤：分享出去的链接（无论 global / shared / private）都应能在
// 社交平台与搜索引擎里显示正确的标题、作者、专辑与封面，否则预览卡片只有站点名。
// 可见性依旧限制「能不能播放/查看内容本身」，只是不再限制描述性元数据。
func (s *Server) metadataForPath(r *http.Request, urlPath string) (seoMetadata, bool) {
	var id string
	switch {
	case entryDetailRe.MatchString(urlPath):
		id = entryDetailRe.FindStringSubmatch(urlPath)[1]
	case entryPlayRe.MatchString(urlPath):
		id = entryPlayRe.FindStringSubmatch(urlPath)[1]
	default:
		return seoMetadata{}, false
	}

	entry, err := s.store.GetEntry(r.Context(), id)
	if err != nil || entry.DeletedAt != nil {
		return seoMetadata{}, false
	}

	base := absoluteBaseURL(r)
	meta := seoMetadata{
		Title:       entry.Title,
		Kind:        entry.Kind,
		Canonical:   base + urlPath,
		ImageURL:    base + "/api/media/entries/" + entry.ID + "/cover?size=large",
		ImageSmall:  base + "/api/media/entries/" + entry.ID + "/cover?size=small",
		DurationSec: durationSeconds(entry),
	}
	if entry.Artist != nil {
		meta.Artist = *entry.Artist
	}
	if entry.Album != nil {
		meta.Album = *entry.Album
	}

	parts := make([]string, 0, 5)
	if meta.Artist != "" {
		parts = append(parts, meta.Artist)
	}
	if meta.Album != "" {
		parts = append(parts, "专辑《"+meta.Album+"》")
	}
	if meta.Kind == "mv" {
		parts = append(parts, "MV")
	}
	if meta.DurationSec > 0 {
		parts = append(parts, formatDurationCN(meta.DurationSec))
	}
	meta.Description = entry.Title
	if len(parts) > 0 {
		meta.Description += " - " + strings.Join(parts, " · ")
	}
	meta.Description += "｜个人音乐站"
	return meta, true
}

// injectMetadata 把标题、描述与社交卡片标签写进 index.html。
func injectMetadata(page string, meta seoMetadata) string {
	siteTitle := meta.Title + " - 个人音乐站"
	if meta.Artist != "" {
		siteTitle = meta.Title + " · " + meta.Artist + " - 个人音乐站"
	}

	// <title>
	page = titleRe.ReplaceAllString(page, "<title>"+esc(siteTitle)+"</title>")
	// description
	page = descRe.ReplaceAllString(page,
		`<meta name="description" content="`+esc(meta.Description)+`" />`)

	ogType := "music.song"
	if meta.Kind == "mv" {
		ogType = "video.other"
	}

	var b strings.Builder
	b.WriteString("\n    <!-- 服务端注入的社交与结构化元数据 -->")
	b.WriteString("\n    <link rel=\"canonical\" href=\"" + esc(meta.Canonical) + "\" />")
	b.WriteString("\n    <meta property=\"og:type\" content=\"" + ogType + "\" />")
	b.WriteString("\n    <meta property=\"og:site_name\" content=\"个人音乐站\" />")
	b.WriteString("\n    <meta property=\"og:title\" content=\"" + esc(siteTitle) + "\" />")
	b.WriteString("\n    <meta property=\"og:description\" content=\"" + esc(meta.Description) + "\" />")
	b.WriteString("\n    <meta property=\"og:url\" content=\"" + esc(meta.Canonical) + "\" />")
	b.WriteString("\n    <meta property=\"og:image\" content=\"" + esc(meta.ImageURL) + "\" />")
	b.WriteString("\n    <meta property=\"og:image:width\" content=\"512\" />")
	b.WriteString("\n    <meta property=\"og:image:height\" content=\"512\" />")
	b.WriteString("\n    <link rel=\"image_src\" href=\"" + esc(meta.ImageSmall) + "\" />")
	b.WriteString("\n    <meta itemprop=\"image\" content=\"" + esc(meta.ImageSmall) + "\" />")
	b.WriteString("\n    <meta name=\"twitter:card\" content=\"summary\" />")
	b.WriteString("\n    <meta name=\"twitter:title\" content=\"" + esc(siteTitle) + "\" />")
	b.WriteString("\n    <meta name=\"twitter:description\" content=\"" + esc(meta.Description) + "\" />")
	b.WriteString("\n    <meta name=\"twitter:image\" content=\"" + esc(meta.ImageURL) + "\" />")
	if meta.Artist != "" {
		b.WriteString("\n    <meta property=\"music:musician\" content=\"" + esc(meta.Artist) + "\" />")
	}
	if meta.Album != "" {
		b.WriteString("\n    <meta property=\"music:album\" content=\"" + esc(meta.Album) + "\" />")
	}
	if meta.DurationSec > 0 {
		b.WriteString("\n    <meta property=\"music:duration\" content=\"" +
			strconv.FormatInt(meta.DurationSec, 10) + "\" />")
	}

	// JSON-LD：MusicRecording（歌曲）或 VideoObject（MV）
	b.WriteString("\n    <script type=\"application/ld+json\">")
	b.WriteString(jsonLD(meta))
	b.WriteString("</script>")

	// 插到 head 结束前（优先用占位注释，便于人工排查）
	if strings.Contains(page, seoMark) {
		page = strings.Replace(page, seoMark, b.String(), 1)
	} else {
		page = strings.Replace(page, "</head>", b.String()+"\n  </head>", 1)
	}
	return page
}

func jsonLD(meta seoMetadata) string {
	var b strings.Builder
	b.WriteString(`{"@context":"https://schema.org",`)
	if meta.Kind == "mv" {
		b.WriteString(`"@type":"VideoObject",`)
	} else {
		b.WriteString(`"@type":"MusicRecording",`)
	}
	b.WriteString(`"name":` + jsonString(meta.Title))
	if meta.Artist != "" {
		b.WriteString(`,"byArtist":{"@type":"MusicGroup","name":` + jsonString(meta.Artist) + `}`)
	}
	if meta.Album != "" {
		b.WriteString(`,"inAlbum":{"@type":"MusicAlbum","name":` + jsonString(meta.Album) + `}`)
	}
	if meta.DurationSec > 0 {
		b.WriteString(`,"duration":"PT` + strconv.FormatInt(meta.DurationSec, 10) + `S"`)
	}
	b.WriteString(`,"image":[` + jsonString(meta.ImageURL) + `,` + jsonString(meta.ImageSmall) + `]`)
	b.WriteString(`,"url":` + jsonString(meta.Canonical))
	b.WriteString(`,"description":` + jsonString(meta.Description))
	b.WriteString(`}`)
	return b.String()
}

// jsonString 把字符串编码成 JSON 字面量（同时避免 </script> 提前闭合）。
func jsonString(v string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`,
		"<", `\u003c`, ">", `\u003e`, "&", `\u0026`,
	)
	return `"` + replacer.Replace(v) + `"`
}

func esc(v string) string { return html.EscapeString(v) }

// absoluteBaseURL 拼出「客户端实际访问」的站点根地址。
//
// 反向代理（Caddy / Nginx）下后端只看到 http，必须依赖转发头才能生成正确的
// https 地址——tus 上传地址、OG/JSON-LD 的绝对 URL 都依赖它。
// 支持的写法：X-Forwarded-Proto/Host，以及标准的 Forwarded: proto=https;host=...
func absoluteBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}

	host := r.Host

	if proto := firstHeaderValue(r.Header.Get("X-Forwarded-Proto")); proto == "http" || proto == "https" {
		scheme = proto
	}
	if fwdHost := firstHeaderValue(r.Header.Get("X-Forwarded-Host")); fwdHost != "" {
		host = fwdHost
	}

	if forwarded := r.Header.Get("Forwarded"); forwarded != "" {
		for _, part := range strings.Split(forwarded, ";") {
			part = strings.TrimSpace(part)
			switch {
			case strings.HasPrefix(strings.ToLower(part), "proto="):
				if v := strings.Trim(strings.SplitN(part, "=", 2)[1], `"`); v == "http" || v == "https" {
					scheme = v
				}
			case strings.HasPrefix(strings.ToLower(part), "host="):
				if v := strings.Trim(strings.SplitN(part, "=", 2)[1], `"`); v != "" {
					host = v
				}
			}
		}
	}

	return scheme + "://" + host
}

// firstHeaderValue 取逗号分隔头里的第一个值（多级代理会追加）。
func firstHeaderValue(v string) string {
	if v == "" {
		return ""
	}
	return strings.Trim(strings.TrimSpace(strings.Split(v, ",")[0]), `"`)
}

func durationSeconds(entry store.Entry) int64 {
	for i := range entry.Relations {
		if d := entry.Relations[i].File.DurationMS; d != nil && *d > 0 {
			return *d / 1000
		}
	}
	return 0
}

// formatDurationCN 输出「3:37」风格的时长文案。
func formatDurationCN(seconds int64) string {
	if seconds <= 0 {
		return ""
	}
	return strconv.FormatInt(seconds/60, 10) + ":" +
		strconv.FormatInt(seconds%60, 10)
}

// cleanRoutePath 归一化路由路径（去掉尾部斜杠、多层斜杠）。
func cleanRoutePath(p string) string {
	if p == "" {
		return "/"
	}
	return path.Clean("/" + strings.TrimPrefix(p, "/"))
}
