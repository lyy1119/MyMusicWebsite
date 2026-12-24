package media

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"time"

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
