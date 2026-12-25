package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ExtractAudio 从视频里抽出音频（AAC 192k），用于「上传 MV 同时入库歌曲」。
// 需要环境里有 ffmpeg，否则返回 ErrFFmpegUnavailable。
func ExtractAudio(ctx context.Context, srcPath, dstPath string) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", srcPath,
		"-vn", "-c:a", "aac", "-b:a", "192k",
		"-movflags", "+faststart",
		dstPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg 抽音频失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TranscodeAudio 把无损/高规格音频转成网页通用的 AAC（m4a，faststart）。
// Chrome 等浏览器对 24bit/96k 级别的 FLAC 支持并不稳定，转一档 AAC 做兜底。
func TranscodeAudio(ctx context.Context, srcPath, dstPath, bitrate string) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if bitrate == "" {
		bitrate = "320k"
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", srcPath,
		"-vn", "-map_metadata", "-1",
		// 统一重采样到 48kHz：96k/192k 的高规格源在部分浏览器解码器上不稳
		"-ar", "48000",
		"-c:a", "aac", "-b:a", bitrate,
		"-movflags", "+faststart",
		dstPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg 音频转码失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TranscodeAudioToFlac 同档保留源采样规格，仅 Hi-Res 向下派生无损档时转换为 16/44.1。
func TranscodeAudioToFlac(ctx context.Context, srcPath, dstPath string, preserve bool) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", srcPath, "-vn", "-map", "0:a:0"}
	args = append(args, "-map_metadata", "-1", "-metadata", "comment=MyMusicWebsite playback", "-c:a", "flac")
	if !preserve {
		args = append(args, "-sample_fmt", "s16", "-ar", "44100")
	}
	args = append(args, dstPath)
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg FLAC 转码失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TranscodeAudioToOgg 把无损音频重新封装成 Ogg(FLAC)：不改变位深/采样率，
// 只换容器。部分浏览器对裸 .flac 流的接受度不稳定，Ogg 封装的兼容性更好。
func TranscodeAudioToOgg(ctx context.Context, srcPath, dstPath string) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", srcPath,
		"-vn", "-map", "0:a:0",
		"-c:a", "flac", // 无损重封装，不重新量化
		"-f", "ogg",
		dstPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg Ogg 封装失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if stat, err := os.Stat(dstPath); err != nil || stat.Size() == 0 {
		return fmt.Errorf("ffmpeg Ogg 封装失败: 输出为空")
	}
	return nil
}
