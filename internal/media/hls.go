package media

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// PackageHLS 产物仅含相对 URI。FFmpeg 在私有临时目录中同时创建清单和分片文件。
// 不传递标题、内嵌封面或输入文件名，避免泄漏元数据和影响首片加载。
func PackageHLS(ctx context.Context, src, dir, kind, codec, bitrate string) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{"-nostdin", "-y", "-hide_banner", "-loglevel", "error", "-i", src, "-map_metadata", "-1", "-map_chapters", "-1"}
	if kind == "video" {
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-c", "copy")
	} else {
		args = append(args, "-map", "0:a:0")
		switch strings.ToLower(codec) {
		case "flac", "aac":
			args = append(args, "-c:a", "copy")
		default:
			// 旧 Vorbis 等副本保留原文件，单独生成网页兼容的 HLS 音轨。
			if bitrate == "" {
				return fmt.Errorf("无法无损封装音轨 %q，保留原播放副本", codec)
			}
			args = append(args, "-c:a", "aac", "-ar", "48000", "-b:a", bitrate)
		}
	}
	args = append(args, "-strict", "-2", "-f", "hls", "-hls_segment_type", "fmp4", "-hls_flags", "single_file",
		"-hls_time", "6", "-hls_playlist_type", "vod", "-hls_segment_filename", "media.m4s", "index.m3u8")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("生成 HLS 失败: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
