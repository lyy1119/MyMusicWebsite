package api

import (
	"math"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func TestLoudnessGainFormula(t *testing.T) {
	// 目标 -14，实测 -24 → ΔL = +10dB → G = 10^(10/20) ≈ 3.162
	if got := loudnessGain(-24, -14); math.Abs(got-3.162) > 0.01 {
		t.Fatalf("gain(-24,-14) = %v，期望约 3.162", got)
	}
	// 目标 -16，实测 -16 → 1
	if got := loudnessGain(-16, -16); got != 1 {
		t.Fatalf("同响度应增益 1，实际 %v", got)
	}
	// 太安静的源被限制在 10，避免离谱增益
	if got := loudnessGain(-70, -16); got != 10 {
		t.Fatalf("极小响度应钳到 10，实际 %v", got)
	}
	// 太响的源被限制在 0.1（目标 -16、实测 +4 → ΔL = -20dB → 0.1，再响就钳住）
	if got := loudnessGain(4, -16); got != 0.1 {
		t.Fatalf("极大响度应钳到 0.1，实际 %v", got)
	}
	if got := loudnessGain(10, -16); got != 0.1 {
		t.Fatalf("极大响度应钳到 0.1，实际 %v", got)
	}
}

func TestLowestQualityPlaybackFile(t *testing.T) {
	q := func(s string) *string { return &s }
	rel := func(role, quality, source string, fileID string) store.Relation {
		return store.Relation{Role: role, Quality: q(quality), Source: source, File: store.File{ID: fileID}}
	}
	// 歌曲：取档位最低的 audio（fluent），同档位优先转码产物
	song := store.Entry{
		ID: "e1", Kind: "song",
		Relations: []store.Relation{
			rel("audio", "hires", "upload", "f-hires-src"),
			rel("audio", "standard", "transcoded", "f-std"),
			rel("audio", "fluent", "transcoded", "f-fluent"),
			rel("audio", "fluent", "transcoded", "f-fluent-2"),
		},
	}
	file, ok := lowestQualityPlaybackFile(song)
	if !ok || file.ID != "f-fluent" {
		t.Fatalf("歌曲应取 fluent 文件，实际 %+v ok=%v", file, ok)
	}
	// 没有转码产物时取源文件
	song2 := store.Entry{ID: "e2", Kind: "song", Relations: []store.Relation{rel("audio", "hq", "upload", "f-src")}}
	if file, ok := lowestQualityPlaybackFile(song2); !ok || file.ID != "f-src" {
		t.Fatalf("没有更低档时应取源文件，实际 %+v ok=%v", file, ok)
	}
	// MV：取最低清晰度（video_web_low），没有则回退更高档/原始视频
	mv := store.Entry{
		ID: "e3", Kind: "mv",
		Relations: []store.Relation{
			rel("video", "", "upload", "f-v"),
			rel("video_web", "", "transcoded", "f-web"),
			rel("video_web_low", "", "transcoded", "f-low"),
		},
	}
	if file, ok := lowestQualityPlaybackFile(mv); !ok || file.ID != "f-low" {
		t.Fatalf("MV 应取 video_web_low，实际 %+v ok=%v", file, ok)
	}
	mv2 := store.Entry{ID: "e4", Kind: "mv", Relations: []store.Relation{rel("video", "", "upload", "f-v")}}
	if file, ok := lowestQualityPlaybackFile(mv2); !ok || file.ID != "f-v" {
		t.Fatalf("MV 只有原始视频时应取 video，实际 %+v ok=%v", file, ok)
	}
}
