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
	if ext := filepath.Ext(name); ext != "" {
		if t := mime.TypeByExtension(strings.ToLower(ext)); t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

// ContentPath 返回相对 MEDIA_ROOT 的分层路径：ab/cd/<sha><ext>。
func ContentPath(sha, ext string) string {
	if len(sha) < 4 {
		return filepath.Join(sha+ext)
	}
	return filepath.Join(sha[0:2], sha[2:4], sha+ext)
}

var (
	probeOnce sync.Once
	probePath string
)

func ffprobePath() string {
	probeOnce.Do(func() {
		if p, err := exec.LookPath("ffprobe"); err == nil {
			probePath = p
		}
	})
	return probePath
}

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
			CodecName     string `json:"codec_name"`
			SampleRate    string `json:"sample_rate"`
			Channels      int    `json:"channels"`
			BitRate       string `json:"bit_rate"`
			BitsPerRawSmp int    `json:"bits_per_raw_sample"`
			Width         int    `json:"width"`
			Height        int    `json:"height"`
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
	for _, st := range raw.Streams {
		if st.CodecName != "" && p.Codec == nil {
			c := st.CodecName
			p.Codec = &c
		}
		if st.SampleRate != "" && p.SampleRate == nil {
			if sr, err := strconv.ParseInt(st.SampleRate, 10, 64); err == nil && sr > 0 {
				p.SampleRate = &sr
			}
		}
		if st.Channels > 0 && p.Channels == nil {
			ch := int64(st.Channels)
			p.Channels = &ch
		}
		if st.BitsPerRawSmp > 0 && p.BitsPerSample == nil {
			b := int64(st.BitsPerRawSmp)
			p.BitsPerSample = &b
		}
		if st.Width > 0 && p.Width == nil {
			w := int64(st.Width)
			h := int64(st.Height)
			p.Width = &w
			p.Height = &h
		}
		if p.BitrateKbps == nil && st.BitRate != "" {
			if br, err := strconv.ParseInt(st.BitRate, 10, 64); err == nil && br > 0 {
				kbps := br / 1000
				p.BitrateKbps = &kbps
			}
		}
	}
	return p, nil
}
