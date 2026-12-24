package api

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 允许播放的画质白名单（由上传者/管理员在条目里勾选）。
//
// 客户端用的画质取值与 uid 一一对应，键按「播放类型」分组存放：
//
//	audio: hires / lossless / lossless_ogg / hq / standard / fluent / original(原声)
//	video: fluent(480p) / medium(720p) / high(1080p) / original(原画)
//
// 注意 audio 的 fluent 与 video 的 fluent 同名但含义不同，所以必须按 kind 分组。
var (
	// 播放兼容历史 Ogg 文件，创建和默认偏好只接受五个正式档位。
	audioTierQualities = playbackAudioTiers()
	audioQualities     = append(slices.Clone(audioTierQualities), "original")
	videoQualities     = []string{"fluent", "medium", "high", "original"}
)

// qualityAliases 把历史上/别处可能出现的取值归一成客户端取值。
var qualityAliases = map[string]string{
	"low":      "fluent",
	"480":      "fluent",
	"480p":     "fluent",
	"720":      "medium",
	"720p":     "medium",
	"1080":     "high",
	"1080p":    "high",
	"source":   "original",
	"raw":      "original",
	"auto":     "",
	"original": "original",
}

// normalizeQuality 返回客户端约定的画质键；未知取值原样返回（用于后续判定不在白名单）。
func normalizeQuality(kind, quality string) string {
	q := strings.ToLower(strings.TrimSpace(quality))
	if q == "" {
		return ""
	}
	if alias, ok := qualityAliases[q]; ok {
		return alias
	}
	return q
}

// knownQualities 返回某类型下的合法画质键集合。
func knownQualities(kind string) map[string]bool {
	list := audioQualities
	if kind == "video" {
		list = videoQualities
	}
	out := make(map[string]bool, len(list))
	for _, q := range list {
		out[q] = true
	}
	return out
}

// parseAllowedQualities 解析条目上的白名单 JSON。
// 返回 (map, false) 表示「未做限制，全部允许」。
func parseAllowedQualities(raw string) (map[string]map[string]bool, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	var decoded map[string][]string
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		// 数据坏了就当没限制，避免整条不可播放
		return nil, false
	}
	out := make(map[string]map[string]bool, len(decoded))
	for kind, list := range decoded {
		set := make(map[string]bool, len(list))
		for _, q := range list {
			set[normalizeQuality(kind, q)] = true
		}
		out[kind] = set
	}
	return out, true
}

// entryAllowsQuality 判断某条目的某类型画质是否允许播放。
// kind: audio | video；quality 传客户端取值（空串表示「自动」，由调用方另行回退）。
func entryAllowsQuality(e store.Entry, kind, quality string) bool {
	allowed, restricted := parseAllowedQualities(e.AllowedQualities)
	if !restricted {
		return true
	}
	set, ok := allowed[kind]
	if !ok {
		// 该类没被列出 ⇒ 未限制
		return true
	}
	return set[normalizeQuality(kind, quality)]
}

// kindRestricted 判断某类型是否被显式限制了（用于「自动」档回退时决定要不要过滤）。
func kindRestricted(e store.Entry, kind string) bool {
	allowed, restricted := parseAllowedQualities(e.AllowedQualities)
	if !restricted {
		return false
	}
	_, ok := allowed[kind]
	return ok
}

// relationQualityKey 把一条关联折算成客户端画质键（用于「自动」选路时过滤）。
func relationQualityKey(rel *store.Relation) string {
	switch rel.Role {
	case "video_web":
		return "high"
	case "video_web_720":
		return "medium"
	case "video_web_low":
		return "fluent"
	case "video":
		return "original"
	case "audio":
		if rel.Quality != nil {
			return normalizeQuality("audio", *rel.Quality)
		}
		// 无 quality 的原始音轨视为 Hi-Res（最高档）
		return "hires"
	}
	return ""
}

// allowedQualitiesForView 生成给前端的允许列表；未限制时返回 nil（前端据此不过滤）。
func allowedQualitiesForView(e store.Entry) map[string][]string {
	allowed, restricted := parseAllowedQualities(e.AllowedQualities)
	if !restricted {
		return nil
	}
	out := make(map[string][]string, len(allowed))
	for kind, set := range allowed {
		list := make([]string, 0, len(set))
		for q := range set {
			list = append(list, q)
		}
		sort.Strings(list)
		out[kind] = list
	}
	return out
}

// validateAllowedQualities 校验并规范化 PATCH 提交的白名单。
// 返回要落库的 JSON 字符串（"{}" 表示全部禁止）。
func validateAllowedQualities(body map[string][]string) (string, string) {
	clean := make(map[string][]string, len(body))
	for kind, list := range body {
		if kind != "audio" && kind != "video" {
			return "", "allowed_qualities 只支持 audio / video"
		}
		known := knownQualities(kind)
		seen := make(map[string]bool, len(list))
		cleaned := make([]string, 0, len(list))
		for _, q := range list {
			key := normalizeQuality(kind, q)
			if key == "" {
				continue
			}
			if !known[key] {
				return "", "未知的画质取值：" + q
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			cleaned = append(cleaned, key)
		}
		sort.Strings(cleaned)
		clean[kind] = cleaned
	}
	encoded, err := json.Marshal(clean)
	if err != nil {
		return "", "画质白名单序列化失败"
	}
	return string(encoded), ""
}

func playbackAudioTiers() []string {
	tiers := slices.Clone(media.AudioTierOrder)
	slices.Reverse(tiers)
	return slices.Insert(tiers, slices.Index(tiers, "lossless")+1, "lossless_ogg")
}

// exactAudioRelation 供播放和下载共用。原声只指向源文件，普通档位优先同档转码。
func exactAudioRelation(e store.Entry, q string) *store.Relation {
	if q == "original" {
		return findSourceAudioRelation(e)
	}
	var source *store.Relation
	for i := range e.Relations {
		r := &e.Relations[i]
		if r.Role != "audio" || r.Quality == nil || *r.Quality != q {
			continue
		}
		if r.Source == "transcoded" {
			return r
		}
		if source == nil || r.IsPrimary {
			source = r
		}
	}
	return source
}

// 仅播放允许在请求档位缺失时回退，调用方已检查请求档位的白名单。
func pickAudioRelation(e store.Entry, want string, restricted bool) *store.Relation {
	if r := exactAudioRelation(e, want); r != nil || want == "original" {
		return r
	}
	for _, q := range audioTierQualities {
		if restricted && !entryAllowsQuality(e, "audio", q) {
			continue
		}
		if r := exactAudioRelation(e, q); r != nil {
			return r
		}
	}
	return nil
}
