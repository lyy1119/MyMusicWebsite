package media

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestInferAudioTier(t *testing.T) {
	cases := []struct {
		name       string
		codec      string
		bitrate    int64
		bits       int64
		sampleRate int64
		want       string
		original   bool
	}{
		// 落在区间内：直接算该档位
		{"MP3 320k -> hq", "mp3", 320, 0, 0, "hq", false},
		{"MP3 256k -> hq", "mp3", 256, 0, 0, "hq", false},
		{"AAC 192k -> standard", "aac", 192, 0, 0, "standard", false},
		{"MP3 128k -> standard", "mp3", 128, 0, 0, "standard", false},
		{"AAC 98k -> fluent", "aac", 98, 0, 0, "fluent", false},
		{"AAC 96k -> fluent", "aac", 96, 0, 0, "fluent", false},
		{"FLAC 900k -> lossless", "flac", 900, 16, 44100, "lossless", false},
		{"FLAC 1411k -> lossless", "flac", 1411, 16, 44100, "lossless", false},
		{"FLAC 2000k -> hires", "flac", 2000, 24, 96000, "hires", false},
		{"FLAC 1500k -> hires", "flac", 1500, 24, 48000, "hires", false},
		// 没落区间：取相邻更低一档，并标记为原声
		{"AAC 110k -> fluent(原声)", "aac", 110, 0, 0, "fluent", true},
		{"MP3 500k -> hq(原声)", "mp3", 500, 0, 0, "hq", true},
		{"FLAC 1450k -> lossless(原声)", "flac", 1450, 24, 96000, "lossless", true},
		// 码率未知：按编码/位深推断
		{"FLAC 16bit/44.1k 未知码率 -> lossless", "flac", 0, 16, 44100, "lossless", false},
		{"FLAC 24bit/96k 未知码率 -> hires", "flac", 0, 24, 96000, "hires", false},
		{"未知码率未知编码 -> fluent", "", 0, 0, 0, "fluent", false},
	}
	for _, c := range cases {
		got, orig := InferAudioTier(c.codec, c.bitrate, c.bits, c.sampleRate)
		if got != c.want || orig != c.original {
			t.Errorf("%s: InferAudioTier(%q,%d,%d,%d)=(%q,%v), want (%q,%v)",
				c.name, c.codec, c.bitrate, c.bits, c.sampleRate, got, orig, c.want, c.original)
		}
	}
}

func TestTranscodeTiersForSource(t *testing.T) {
	cases := []struct {
		source string
		want   []string
	}{
		{"fluent", nil},
		{"standard", []string{"fluent"}},
		{"hq", []string{"standard", "fluent"}},
		{"lossless", []string{"hq", "standard", "fluent"}},
		// Hi-Res 源也要再转一个 1500kbps 的 Hi-Res
		{"hires", []string{"hires", "lossless", "hq", "standard", "fluent"}},
		{"lossless_ogg", []string{"hq", "standard", "fluent"}},
	}
	for _, c := range cases {
		got := TranscodeTiersForSource(c.source)
		if len(got) != len(c.want) {
			t.Fatalf("TranscodeTiersForSource(%q)=%v, want %v", c.source, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("TranscodeTiersForSource(%q)=%v, want %v", c.source, got, c.want)
			}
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

func TestKindFor(t *testing.T) {
	cases := []struct {
		name string
		mime string
		want string
	}{
		{"a.mp3", "audio/mpeg", "audio"},
		{"a.flac", "audio/flac", "audio"},
		{"a.m4a", "audio/mp4", "audio"},
		{"v.mp4", "video/mp4", "video"},
		{"v.mkv", "video/x-matroska", "video"},
		{"c.png", "image/png", "image"},
		{"c.jpg", "image/jpeg", "image"},
		{"l.lrc", "text/plain", "lyrics"},
		{"l.txt", "text/plain", "lyrics"},
		{"weird.bin", "application/octet-stream", "other"},
	}
	for _, c := range cases {
		if got := KindFor(c.name, c.mime); got != c.want {
			t.Fatalf("KindFor(%q,%q)=%q，期望 %q", c.name, c.mime, got, c.want)
		}
	}
}

func TestDetectMIME(t *testing.T) {
	cases := map[string]string{
		"a.mp3":  "audio/mpeg",
		"a.flac": "audio/flac",
		"a.m4a":  "audio/mp4",
		"a.ogg":  "audio/ogg",
		"v.mp4":  "video/mp4",
		"v.mkv":  "video/x-matroska",
		"c.png":  "image/png",
		"c.webp": "image/webp",
		"x.lrc":  "text/plain; charset=utf-8",
	}
	for name, want := range cases {
		if got := DetectMIME(name); got != want {
			t.Fatalf("DetectMIME(%q)=%q，期望 %q", name, got, want)
		}
	}
}

func TestContentPath(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	got := ContentPath(sha, ".mp3")
	// 内容寻址：前四位两级目录 + 完整哈希 + 扩展名
	want := "01/23/" + sha + ".mp3"
	if got != want {
		t.Fatalf("ContentPath=%q，期望 %q", got, want)
	}
	// 扩展名大小写统一为小写
	if got := ContentPath(sha, ".FLAC"); got != "01/23/"+sha+".flac" {
		t.Fatalf("扩展名应转小写: %q", got)
	}
}

func TestInferQualityBoundaries(t *testing.T) {
	if q := InferQuality("flac", 900, 24, 96000); q == "" {
		t.Fatal("flac 高解析应给出档位")
	}
	if q := InferQuality("aac", 320, 16, 44100); q == "" {
		t.Fatal("aac 320k 应给出档位")
	}
}

func TestTranscodeTiersForSourceWithFlac(t *testing.T) {
	cases := []struct {
		source string
		flac   bool
		want   []string
	}{
		// 非 FLAC 与原来一致
		{"hq", false, []string{"standard", "fluent"}},
		{"lossless", false, []string{"hq", "standard", "fluent"}},
		// FLAC 源：同档位也要转一份 OGG（lostless → Ogg FLAC，码率不变；有损档 → Ogg Vorbis）
		{"lossless", true, []string{"lossless", "hq", "standard", "fluent"}},
		{"hires", true, []string{"hires", "lossless", "hq", "standard", "fluent"}},
		{"hq", true, []string{"hq", "standard", "fluent"}},
		{"standard", true, []string{"standard", "fluent"}},
		{"fluent", true, []string{"fluent"}},
		{"lossless_ogg", true, []string{"lossless", "hq", "standard", "fluent"}},
	}
	for _, c := range cases {
		got := TranscodeTiersForSourceWithFlac(c.source, c.flac)
		if len(got) != len(c.want) {
			t.Fatalf("TranscodeTiersForSourceWithFlac(%q,%v)=%v, want %v", c.source, c.flac, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("TranscodeTiersForSourceWithFlac(%q,%v)=%v, want %v", c.source, c.flac, got, c.want)
			}
		}
	}
}
