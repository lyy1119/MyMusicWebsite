package media

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestInferQuality(t *testing.T) {
	cases := []struct {
		name       string
		codec      string
		bitrate    int64
		bits       int64
		sampleRate int64
		want       string
	}{
		{"FLAC 16bit/44.1k -> lossless", "flac", 0, 16, 44100, "lossless"},
		{"FLAC 24bit/96k -> hires", "flac", 0, 24, 96000, "hires"},
		{"FLAC 16bit/48k -> lossless（Hi-Res 需 24bit 或 >48k）", "flac", 0, 16, 48000, "lossless"},
		{"PCM 24bit -> hires", "pcm_s24le", 0, 24, 48000, "hires"},
		{"MP3 320k -> hq", "mp3", 320, 0, 0, "hq"},
		{"AAC 192k -> hq", "aac", 192, 0, 0, "hq"},
		{"AAC 96k -> fluent", "aac", 96, 0, 0, "fluent"},
		{"MP3 128k -> fluent", "mp3", 128, 0, 0, "fluent"},
		{"未知码率 -> fluent", "", 0, 0, 0, "fluent"},
	}
	for _, c := range cases {
		if got := InferQuality(c.codec, c.bitrate, c.bits, c.sampleRate); got != c.want {
			t.Errorf("%s: InferQuality(%q,%d,%d,%d)=%q, want %q",
				c.name, c.codec, c.bitrate, c.bits, c.sampleRate, got, c.want)
		}
	}
}

func TestGuessFromFilename(t *testing.T) {
	cases := []struct {
		name       string
		wantTitle  string
		wantArtist string
	}{
		{"Artist - Title.mp3", "Title", "Artist"},
		{"01 - Artist - Title.flac", "Title", "Artist"},
		{"01. Song.m4a", "Song", ""},
		{"无标签歌曲.mp3", "无标签歌曲", ""},
		{"A_B.mp3", "B", "A"},
	}
	for _, c := range cases {
		title, artist := GuessFromFilename(c.name)
		if title != c.wantTitle || artist != c.wantArtist {
			t.Errorf("GuessFromFilename(%q)=(%q,%q), want (%q,%q)",
				c.name, title, artist, c.wantTitle, c.wantArtist)
		}
	}
}

func TestRenderCoverSquare(t *testing.T) {
	// 构造一张 1000x400 的横图，验证输出是正方形且尺寸正确
	src := image.NewRGBA(image.Rect(0, 0, 1000, 400))
	for y := 400 / 2; y < 400/2+10; y++ {
		for x := 0; x < 1000; x++ {
			src.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}

	for _, size := range []int{CoverLargeSize, CoverSmallSize} {
		out, err := RenderCover(src, size)
		if err != nil {
			t.Fatalf("RenderCover(%d): %v", size, err)
		}
		img, format, err := image.Decode(bytes.NewReader(out.Data))
		if err != nil {
			t.Fatalf("解码输出失败: %v", err)
		}
		if format != "png" {
			t.Errorf("输出格式应为 png，实际 %s", format)
		}
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Errorf("输出尺寸应为 %dx%d，实际 %dx%d", size, size, b.Dx(), b.Dy())
		}
	}
}
