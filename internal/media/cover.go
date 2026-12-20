package media

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	// 注册解码器
	_ "image/gif"

	xdraw "golang.org/x/image/draw"
)

// 封面尺寸对齐 Readme 1.3：大图 512x512、小图 64x64。
const (
	// 封面三档尺寸：512 详情大图、128 媒体库卡片图标、64 列表小图
	CoverLargeSize  = 512
	CoverMediumSize = 128
	CoverSmallSize  = 64
)

// SavedImage 是生成后的图片文件信息。
type SavedImage struct {
	Data []byte
	MIME string
	Ext  string
}

// DecodeImage 解码任意常见位图（jpeg/png/gif）。
func DecodeImage(data []byte) (image.Image, string, error) {
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	return img, format, nil
}

// RenderCover 把任意比例的原图裁成正方形并缩放到 size x size，输出 PNG。
// 用「中心裁切 + CatmullRom」保证封面不变形、缩小后不糊。
func RenderCover(src image.Image, size int) (SavedImage, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return SavedImage{}, fmt.Errorf("media: 空图像")
	}

	side := w
	if h < side {
		side = h
	}
	// 中心裁切
	x0 := b.Min.X + (w-side)/2
	y0 := b.Min.Y + (h-side)/2
	cropped := image.NewRGBA(image.Rect(0, 0, side, side))
	xdraw.Copy(cropped, image.Point{}, src, image.Rect(x0, y0, x0+side, y0+side), xdraw.Src, nil)

	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), cropped, cropped.Bounds(), xdraw.Over, nil)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return SavedImage{}, err
	}
	return SavedImage{Data: buf.Bytes(), MIME: "image/png", Ext: ".png"}, nil
}

// EncodeOriginal 在无法解码时原样保留（例如 webp 暂不支持裁剪）。
func EncodeOriginal(data []byte, mime string) SavedImage {
	ext := ".img"
	switch strings.ToLower(mime) {
	case "image/png":
		ext = ".png"
	case "image/jpeg", "image/jpg":
		ext = ".jpg"
	case "image/gif":
		ext = ".gif"
	}
	return SavedImage{Data: data, MIME: mime, Ext: ext}
}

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

// DecodeJPEGOrPNG 仅用于测试与调试时快速判断图片类型。
func DecodeJPEGOrPNG(data []byte) (string, error) {
	if _, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
		return "image/jpeg", nil
	}
	if _, err := png.Decode(bytes.NewReader(data)); err == nil {
		return "image/png", nil
	}
	return "", fmt.Errorf("media: 不是 jpeg/png")
}

// WebPlayableVideo 判断源视频能否被主流浏览器直接播放。
// 容器只认 mp4/webm，编码只认 h264/vp8/vp9/av1。
func WebPlayableVideo(codec, mimeType string) bool {
	codec = strings.ToLower(codec)
	mimeType = strings.ToLower(mimeType)
	switch codec {
	case "h264", "avc1", "vp8", "vp9", "av1":
	default:
		return false
	}
	return strings.Contains(mimeType, "mp4") || strings.Contains(mimeType, "webm")
}

// TranscodeVideo 把任意源视频转成浏览器通用的 H.264 + AAC MP4（faststart）。
func TranscodeVideo(ctx context.Context, srcPath, dstPath string) error {
	return TranscodeVideoTo(ctx, srcPath, dstPath, 23, 1080)
}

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

// TranscodeVideoTo 按指定 CRF 与最大高度转码（码率不设上限，兼容旧调用）。
func TranscodeVideoTo(ctx context.Context, srcPath, dstPath string, crf, maxHeight int) error {
	return TranscodeVideoWith(ctx, srcPath, dstPath, VideoTranscodeOptions{CRF: crf, MaxHeight: maxHeight})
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

// GenerateCoverFromVideo 取视频第一帧，居中裁剪成 1:1 并缩放到 size。
// 用于 MV 自动封面（Readme 1.3：MV 默认用视频首帧作封面）。
func GenerateCoverFromVideo(ctx context.Context, srcPath, dstPath string, size int) error {
	bin := ffmpegPath()
	if bin == "" {
		return ErrFFmpegUnavailable
	}
	if size <= 0 {
		size = CoverLargeSize
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	out, err := exec.CommandContext(ctx, bin,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", srcPath,
		"-frames:v", "1",
		// 先按短边居中裁成正方形，再缩放，保证是 1:1 且不变形
		"-vf", fmt.Sprintf("crop='min(iw,ih)':'min(iw,ih)',scale=%d:%d", size, size),
		"-q:v", "2",
		dstPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg 抽封面失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if stat, err := os.Stat(dstPath); err != nil || stat.Size() == 0 {
		return fmt.Errorf("ffmpeg 抽封面失败: 输出为空")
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

// TranscodeAudioToFlacOgg 转码成 Ogg 封装的 FLAC（无损，指定位深/采样率）。
// FLAC 源的无损/Hi-Res 档位用它，保证输出是 Ogg 容器。
func TranscodeAudioToFlacOgg(ctx context.Context, srcPath, dstPath string, bits int, sampleRate int) error {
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
	args = append(args, "-f", "ogg", dstPath)
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg Ogg FLAC 转码失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TranscodeAudioToFlac 把音频转成 FLAC（无损）。
// bits=16 时重采样到 44.1kHz（对应「无损」档，未压缩约 1411kbps）；
// bits=24 时输出 24bit/48kHz（对应「Hi-Res」档，目标约 1500kbps）。
// FLAC 为可变码率，实际码率取决于内容；这里固定位深与采样率。
func TranscodeAudioToFlac(ctx context.Context, srcPath, dstPath string, bits int, sampleRate int) error {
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
