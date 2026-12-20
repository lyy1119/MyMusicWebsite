package media

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dhowden/tag"
)

// Tags 是从内嵌标签里读到的元数据（音频文件才有）。
type Tags struct {
	Title       string
	Artist      string
	Album       string
	Genre       string
	Year        int
	Track       int
	Picture     []byte
	PictureMIME string
}

// ReadTags 解析内嵌标签（ID3v1/v2、MP4/M4A、FLAC、Vorbis、OGG 等）。
// 解析失败不算错误：很多文件本来就没有标签，调用方按「识别不到」处理即可。
func ReadTags(path string) (Tags, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Tags{}, false
	}
	defer f.Close()

	meta, err := tag.ReadFrom(f)
	if err != nil {
		return Tags{}, false
	}

	t := Tags{
		Title:  cleanTag(meta.Title()),
		Artist: cleanTag(meta.Artist()),
		Album:  cleanTag(meta.Album()),
		Genre:  cleanTag(meta.Genre()),
		Year:   meta.Year(),
	}
	if n, _ := meta.Track(); n > 0 {
		t.Track = n
	}
	if pic := meta.Picture(); pic != nil && len(pic.Data) > 0 {
		t.Picture = pic.Data
		t.PictureMIME = pic.MIMEType
		if t.PictureMIME == "" {
			t.PictureMIME = "image/jpeg"
		}
	}

	if t.Title == "" && t.Artist == "" && t.Album == "" && t.Picture == nil {
		return t, false
	}
	return t, true
}

// GuessFromFilename 在没有任何标签时从文件名兜底推断。
// 支持 "01 - 艺术家 - 标题.ext"、"艺术家 - 标题.ext"、"标题.ext"。
func GuessFromFilename(name string) (title, artist string) {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	base = strings.TrimSpace(base)
	if base == "" {
		return "", ""
	}

	// 去掉开头的曲目号："01. xxx" / "01 - xxx" / "01_xxx"
	if idx := strings.IndexAny(base, ".-_ "); idx > 0 && idx <= 3 {
		if _, err := strconv.Atoi(base[:idx]); err == nil {
			rest := strings.TrimLeft(base[idx:], ".-_ ")
			if rest != "" {
				base = rest
			}
		}
	}

	// 常见分隔： " - "、" – "、"_"
	for _, sep := range []string{" - ", " – ", " — ", "_"} {
		if parts := strings.SplitN(base, sep, 2); len(parts) == 2 {
			a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			if a != "" && b != "" {
				return b, a // 约定「艺术家 - 标题」
			}
		}
	}
	return base, ""
}

// KindFromProbe 依据文件类型推断条目类型：视频 → mv，其余 → song。
func KindFromProbe(fileKind string) string {
	if fileKind == "video" {
		return "mv"
	}
	return "song"
}

// AudioTierOrder 是音频档位从低到高的顺序（音质阶梯）。
var AudioTierOrder = []string{"fluent", "standard", "hq", "lossless", "hires"}

// 音质档位的码率区间（kbps）：
//
//	流畅   fluent   (0, 98]
//	标准   standard [128, 192]
//	高品质 hq       (192, 320]
//	无损   lossless [700, 1411]
//	Hi-Res hires    [1500, +∞)
//
// InferAudioTier 只按码率判定；没落在任何区间时取相邻更低一档并返回 original=true
// （该上传文件被标记为「原声」）。码率缺失时退回按编码/位深/采样率推断。
func InferAudioTier(codec string, bitrateKbps, bitsPerSample, sampleRate int64) (tier string, original bool) {
	if bitrateKbps > 0 {
		switch {
		case bitrateKbps >= 1500:
			return "hires", false
		case bitrateKbps >= 700 && bitrateKbps <= 1411:
			return "lossless", false
		case bitrateKbps > 192 && bitrateKbps <= 320:
			return "hq", false
		case bitrateKbps >= 128 && bitrateKbps <= 192:
			return "standard", false
		case bitrateKbps <= 98:
			return "fluent", false
		case bitrateKbps < 128: // (98,128) → 相邻更低：流畅
			return "fluent", true
		case bitrateKbps < 700: // (320,700) → 相邻更低：高品质
			return "hq", true
		default: // (1411,1500) → 相邻更低：无损
			return "lossless", true
		}
	}
	// 码率未知（探测不到）时退回按编码推断
	codec = strings.ToLower(codec)
	lossless := map[string]bool{
		"flac": true, "alac": true, "ape": true, "wav": true,
		"pcm_s16le": true, "pcm_s24le": true, "pcm_s32le": true, "pcm_f32le": true,
		"mlp": true, "truehd": true, "dsd_lsbf": true,
	}
	if lossless[codec] || strings.HasPrefix(codec, "pcm_") || strings.HasPrefix(codec, "dsd_") {
		if bitsPerSample > 16 || sampleRate > 48000 {
			return "hires", false
		}
		return "lossless", false
	}
	return "fluent", false
}

// InferQuality 保留旧签名（只返回档位），供暂时不需要「原声」标记的调用方使用。
func InferQuality(codec string, bitrateKbps, bitsPerSample, sampleRate int64) string {
	tier, _ := InferAudioTier(codec, bitrateKbps, bitsPerSample, sampleRate)
	return tier
}

// TierIndex 返回档位在阶梯中的位置（-1 表示不认识的档位）。
func TierIndex(tier string) int {
	for i, t := range AudioTierOrder {
		if t == tier {
			return i
		}
	}
	return -1
}

// TranscodeTiersForSourceWithFlac 在 TranscodeTiersForSource 的基础上处理 FLAC 源：
// FLAC 的转码产物统一用 Ogg 容器，所以 FLAC 源还需要把「自身档位」也转一份 OGG
// （无损/Hi-Res → Ogg FLAC，码率不变；有损档 → 该档码率的 Ogg Vorbis），作为对应音质。
// 如果 FLAC 的码率没落在任何区间（返回的档位是相邻更低档、标记为「原声」），
// 同样按这个更低档向下转成 OGG。
func TranscodeTiersForSourceWithFlac(sourceTier string, flacSource bool) []string {
	tiers := TranscodeTiersForSource(sourceTier)
	if !flacSource {
		return tiers
	}
	own := sourceTier
	if own == "lossless_ogg" {
		own = "lossless"
	}
	if TierIndex(own) < 0 {
		return tiers
	}
	for _, t := range tiers {
		if t == own {
			return tiers // 已经在列表里（Hi-Res 源会转同档 1500kbps）
		}
	}
	return append([]string{own}, tiers...)
}

// TranscodeTiersForSource 返回某个源档位需要转码生成的下级档位（从高到低）。
//
// 规则：只转码严格更低的档位；Hi-Res 例外 —— 源本身就是 Hi-Res 时，
// 也再转一个目标码率 1500kbps 的 Hi-Res（见 Readme 音质阶梯）。
func TranscodeTiersForSource(sourceTier string) []string {
	idx := TierIndex(sourceTier)
	if idx < 0 {
		if sourceTier == "lossless_ogg" { // 历史档位：按无损处理
			idx = TierIndex("lossless")
		} else {
			return nil
		}
	}
	out := make([]string, 0, idx+1)
	if sourceTier == "hires" {
		out = append(out, "hires")
	}
	for i := idx - 1; i >= 0; i-- {
		out = append(out, AudioTierOrder[i])
	}
	return out
}

func cleanTag(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\x00", "")
	return s
}

// ErrNoTags 表示文件里没有可用的内嵌标签。
var ErrNoTags = errors.New("media: no embedded tags")
