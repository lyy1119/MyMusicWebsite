package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
		"-vn",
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

// TranscodeAudioToOggVorbis 转码成 Ogg Vorbis（有损），用于 FLAC 源的下级档位。
func TranscodeAudioToOggVorbis(ctx context.Context, srcPath, dstPath, bitrate string) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if bitrate == "" {
		bitrate = "192k"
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
		// 统一重采样到 48kHz：高采样率源（96k/192k，常见于 >1000kbps 的 FLAC）在
		// libvorbis 高码率档会 encoder setup failed
		"-ar", "48000",
		// libvorbis 在单声道下不接受高码率（例如单声道 320k 会 encoder setup failed），
		// 统一按双声道输出，避免高码率档转码失败
		"-ac", "2",
		"-c:a", "libvorbis", "-b:a", bitrate,
		"-f", "ogg",
		dstPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg Ogg Vorbis 转码失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TranscodeAudioToFlac 按目标档位设置 FLAC 位深与采样率。
// FLAC 源的无损/Hi-Res 档位用它，保证输出是 Ogg 容器。
func TranscodeAudioToFlac(ctx context.Context, srcPath, dstPath string, bits int, sampleRate int, ogg bool) error {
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
	if bits >= 24 {
		args = append(args, "-c:a", "flac", "-sample_fmt", "s32", "-ar", strconv.Itoa(sampleRate))
	} else {
		args = append(args, "-c:a", "flac", "-sample_fmt", "s16", "-ar", strconv.Itoa(sampleRate))
	}
	if ogg {
		args = append(args, "-f", "ogg")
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
