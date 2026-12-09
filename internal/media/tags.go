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

// InferQuality 依据编码与码率推断音质档位，对齐 Readme 1.3 的四档。
//
//	hires    : 无损且位深 >16 或采样率 >48k（如 24bit/96k FLAC）
//	lossless : 无损且 16bit/44.1k（FLAC/ALAC/APE/WAV）
//	hq       : 有损且码率 >= 192kbps
//	fluent   : 其余有损
func InferQuality(codec string, bitrateKbps, bitsPerSample, sampleRate int64) string {
	codec = strings.ToLower(codec)
	lossless := map[string]bool{
		"flac": true, "alac": true, "ape": true, "wav": true,
		"pcm_s16le": true, "pcm_s24le": true, "pcm_s32le": true, "pcm_f32le": true,
		"mlp": true, "truehd": true, "dsd_lsbf": true,
	}
	if lossless[codec] || strings.HasPrefix(codec, "pcm_") || strings.HasPrefix(codec, "dsd_") {
		if bitsPerSample > 16 || sampleRate > 48000 {
			return "hires"
		}
		return "lossless"
	}
	if bitrateKbps >= 192 || strings.HasPrefix(codec, "flac") {
		return "hq"
	}
	return "fluent"
}

func cleanTag(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\x00", "")
	return s
}

// ErrNoTags 表示文件里没有可用的内嵌标签。
var ErrNoTags = errors.New("media: no embedded tags")
