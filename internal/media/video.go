package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// scaleFilter 生成「高度不超过 maxHeight 且宽高为偶数」的缩放表达式。
func scaleFilter(maxHeight int) string {
	if maxHeight <= 0 {
		return "scale=trunc(iw/2)*2:trunc(ih/2)*2"
	}
	// 只在源更高时缩小；逗号需要转义，否则会被当成滤镜分隔符
	return fmt.Sprintf("scale=-2:min(ih\\,%d)", maxHeight)
}

// ErrFFmpegUnavailable 表示没有 ffmpeg，无法转码/抽音轨。
var ErrFFmpegUnavailable = fmt.Errorf("media: ffmpeg 不可用")

// VideoTranscodeOptions 是网页版视频的编码参数。
// 用「CRF + 码率上限」（capped CRF）：画面简单时按 CRF 保证画质，复杂时才顶到 maxrate，
// 避免高动态画面把码率顶到几十 Mbps。
type VideoTranscodeOptions struct {
	CRF        int // 质量基准，越小越好
	MaxHeight  int // 最大高度，<=0 表示不限制
	MaxBitrate int // 码率上限（kbps），<=0 表示不限制
	AudioKbps  int // 音频码率（kbps），<=0 用 128
	Preset     string
}

// TranscodeVideoWith 按完整参数转码成浏览器通用的 H.264 + AAC MP4。
func TranscodeVideoWith(ctx context.Context, srcPath, dstPath string, opt VideoTranscodeOptions) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()

	encoder := H264Encoder()
	if encoder == "" {
		return ErrNoH264Encoder
	}
	if opt.CRF <= 0 {
		opt.CRF = 22
	}
	if opt.AudioKbps <= 0 {
		opt.AudioKbps = 128
	}
	preset := opt.Preset
	if preset == "" {
		// fast 比 veryfast 压缩率高 10-20%，单机离线转码这点时间值得
		preset = "fast"
	}

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", srcPath,
		"-c:v", encoder, "-preset", preset, "-crf", fmt.Sprint(opt.CRF),
		"-profile:v", "high", "-pix_fmt", "yuv420p",
		// 限制高度并保证宽高为偶数（部分浏览器对奇数尺寸解码失败）
		"-vf", scaleFilter(opt.MaxHeight),
	}
	if opt.MaxBitrate > 0 {
		// bufsize 取 1x maxrate：缓冲越大，短片段越容易冲出上限（实测 2x 会超出约 10-70%）
		args = append(args,
			"-maxrate", fmt.Sprintf("%dk", opt.MaxBitrate),
			"-bufsize", fmt.Sprintf("%dk", opt.MaxBitrate),
		)
	}
	args = append(args,
		"-c:a", "aac", "-b:a", fmt.Sprintf("%dk", opt.AudioKbps),
		"-movflags", "+faststart",
		dstPath)

	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg 转码失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ErrNoH264Encoder 表示当前 ffmpeg 没有任何 H.264 编码器可用。
var ErrNoH264Encoder = fmt.Errorf("media: ffmpeg 缺少 H.264 编码器（需要 libx264 或 libopenh264）")

var (
	h264Once    sync.Once
	h264Encoder string
)

// H264Encoder 探测 ffmpeg 可用的 H.264 编码器（libx264 优先，其次 libopenh264）。
// 不同发行版编译选项不同（例如精简版 Alpine 镜像可能没开 GPL 组件），
// 调用前探测可以避免转码时才失败。
func H264Encoder() string {
	h264Once.Do(func() {
		bin := ffmpegPath()
		if bin == "" {
			return
		}
		out, err := exec.Command(bin, "-hide_banner", "-encoders").Output()
		if err != nil {
			return
		}
		encoders := string(out)
		for _, candidate := range []string{"libx264", "libopenh264"} {
			if strings.Contains(encoders, candidate) {
				h264Encoder = candidate
				return
			}
		}
	})
	return h264Encoder
}
