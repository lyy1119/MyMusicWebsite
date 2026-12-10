// Package media 负责物理文件相关的基础能力：内容哈希、类型判定、ffprobe 探测与落盘路径规划。
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrProbeUnavailable 表示环境里没有 ffprobe（本地开发常见），调用方应降级而不是报错。
var ErrProbeUnavailable = errors.New("media: ffprobe 不可用")

// Probe 是 ffprobe 的裁剪结果，对应 files 表的探测字段。
type Probe struct {
	DurationMS    *int64
	BitrateKbps   *int64
	Codec         *string
	SampleRate    *int64
	BitsPerSample *int64
	Channels      *int64
	Width         *int64
	Height        *int64
}

// HashFile 流式计算 SHA-256，并返回文件大小。
func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// KindFor 依据扩展名与 MIME 推断介质类别，与 files.kind 的 CHECK 取值一致。
func KindFor(name, mimeType string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".lrc", ".txt":
		return "lyrics"
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif":
		return "image"
	case ".mp3", ".flac", ".aac", ".m4a", ".wav", ".ogg", ".opus", ".wma", ".ape":
		return "audio"
	case ".mp4", ".mkv", ".mov", ".webm", ".avi", ".flv", ".ts":
		return "video"
	}
	if mimeType != "" {
		if strings.HasPrefix(mimeType, "audio/") {
			return "audio"
		}
		if strings.HasPrefix(mimeType, "video/") {
			return "video"
		}
		if strings.HasPrefix(mimeType, "image/") {
			return "image"
		}
		if strings.HasPrefix(mimeType, "text/") {
			return "lyrics"
		}
	}
	return "other"
}

// DetectMIME 优先用扩展名，其次给出通用二进制类型。
func DetectMIME(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	// .lrc 不在标准 mime 表里，歌词统一按纯文本处理，便于前端直接展示
	if ext == ".lrc" || ext == ".txt" {
		return "text/plain; charset=utf-8"
	}
	if ext != "" {
		if t := mime.TypeByExtension(ext); t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

// ContentPath 返回相对 MEDIA_ROOT 的分层路径：ab/cd/<sha><ext>。
func ContentPath(sha, ext string) string {
	// 扩展名统一小写，避免 .MP3 与 .mp3 落到不同路径导致同一份内容存两遍
	ext = strings.ToLower(ext)
	if len(sha) < 4 {
		return filepath.Join(sha + ext)
	}
	return filepath.Join(sha[0:2], sha[2:4], sha+ext)
}

var (
	probeOnce sync.Once
	probePath string
)

// ffprobePath 依次尝试 FFPROBE_PATH 环境变量与 PATH 中的 ffprobe。
func ffprobePath() string {
	probeOnce.Do(func() {
		if p := strings.TrimSpace(os.Getenv("FFPROBE_PATH")); p != "" {
			probePath = p
			return
		}
		if p, err := exec.LookPath("ffprobe"); err == nil {
			probePath = p
		}
	})
	return probePath
}

var (
	ffmpegOnce sync.Once
	ffmpegBin  string
)

// ffmpegPath 依次尝试 FFMPEG_PATH 环境变量与 PATH 中的 ffmpeg。
func ffmpegPath() string {
	ffmpegOnce.Do(func() {
		if p := strings.TrimSpace(os.Getenv("FFMPEG_PATH")); p != "" {
			ffmpegBin = p
			return
		}
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpegBin = p
		}
	})
	return ffmpegBin
}

// FFmpegAvailable 表示当前环境能否做转码/抽音轨。
func FFmpegAvailable() bool { return ffmpegPath() != "" }

// ProbeAvailable 表示当前环境能否做媒体探测。
func ProbeAvailable() bool { return ffprobePath() != "" }

// ProbeFile 调用 ffprobe 读取媒体信息；未安装时返回 ErrProbeUnavailable。
func ProbeFile(ctx context.Context, path string) (Probe, error) {
	bin := ffprobePath()
	if bin == "" {
		return Probe{}, ErrProbeUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin,
		"-v", "error",
		"-print_format", "json",
		"-show_format", "-show_streams",
		path)
	out, err := cmd.Output()
	if err != nil {
		return Probe{}, err
	}

	var raw struct {
		Format struct {
			Duration string `json:"duration"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			CodecType     string  `json:"codec_type"`
			CodecName     string  `json:"codec_name"`
			SampleRate    flexInt `json:"sample_rate"`
			Channels      flexInt `json:"channels"`
			BitRate       string  `json:"bit_rate"`
			BitsPerRawSmp flexInt `json:"bits_per_raw_sample"`
			Width         flexInt `json:"width"`
			Height        flexInt `json:"height"`
			Disposition   struct {
				AttachedPic flexInt `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return Probe{}, err
	}

	var p Probe
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil && d > 0 {
		ms := int64(d * 1000)
		p.DurationMS = &ms
	}
	if br, err := strconv.ParseInt(raw.Format.BitRate, 10, 64); err == nil && br > 0 {
		kbps := br / 1000
		p.BitrateKbps = &kbps
	}

	// 只从音频流取音频参数，从视频流取分辨率：
	// 音频文件里内嵌的封面图也是一条 video 流，不能把它的宽高当成文件属性。
	for _, st := range raw.Streams {
		switch st.CodecType {
		case "audio":
			if p.Codec == nil && st.CodecName != "" {
				c := st.CodecName
				p.Codec = &c
			}
			if p.SampleRate == nil && st.SampleRate > 0 {
				v := int64(st.SampleRate)
				p.SampleRate = &v
			}
			if p.Channels == nil && st.Channels > 0 {
				v := int64(st.Channels)
				p.Channels = &v
			}
			if p.BitsPerSample == nil && st.BitsPerRawSmp > 0 {
				v := int64(st.BitsPerRawSmp)
				p.BitsPerSample = &v
			}
			if p.BitrateKbps == nil && st.BitRate != "" {
				if br, err := strconv.ParseInt(st.BitRate, 10, 64); err == nil && br > 0 {
					kbps := br / 1000
					p.BitrateKbps = &kbps
				}
			}
		case "video":
			// 音频文件里内嵌的封面图也是 video 流（attached_pic=1），不是真正的画面
			if st.Disposition.AttachedPic == 1 {
				continue
			}
			if st.Width > 0 && p.Width == nil {
				w := int64(st.Width)
				h := int64(st.Height)
				p.Width = &w
				p.Height = &h
			}
			if p.Codec == nil && st.CodecName != "" {
				c := st.CodecName
				p.Codec = &c
			}
		}
	}
	return p, nil
}

// flexInt 兼容 ffprobe 里「同样是整数却可能是字符串」的字段
// （例如 bits_per_raw_sample 会是 "8"），避免整次探测因类型不符被丢弃。
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		*f = flexInt(n)
		return nil
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		*f = flexInt(int64(v))
	}
	return nil
}
