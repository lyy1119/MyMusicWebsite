package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrLoudnessUnavailable 表示环境里没有 ffmpeg，无法做响度分析。
var ErrLoudnessUnavailable = errors.New("media: ffmpeg unavailable for loudness analysis")

// loudnormJSONRe 匹配 loudnorm 过滤器 print_format=json 的输出块（只有一层大括号）。
var loudnormJSONRe = regexp.MustCompile(`(?s)\{[^{}]*"input_i"[^{}]*\}`)

// MeasureLoudness 用 ffmpeg 的 loudnorm 分析滤镜计算整体（integrated）响度，单位 LUFS。
// 只做分析，不转码（输出到 null muxer）。
func MeasureLoudness(ctx context.Context, srcPath string) (float64, error) {
	bin := ffmpegPath()
	if bin == "" {
		return 0, ErrFFmpegUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin,
		"-hide_banner", "-nostats",
		"-i", srcPath,
		"-vn", "-map", "0:a:0",
		"-af", "loudnorm=I=-16:TP=-1.5:LRA=11:print_format=json",
		"-f", "null", "-")
	out, err := cmd.CombinedOutput()
	if err != nil {
		tail := string(out)
		if len(tail) > 400 {
			tail = tail[len(tail)-400:]
		}
		return 0, fmt.Errorf("ffmpeg 响度分析失败: %v: %s", err, strings.TrimSpace(tail))
	}
	return ParseLoudnormOutput(string(out))
}

// ParseLoudnormOutput 从 ffmpeg loudnorm 的输出里解析 input_i（LUFS）。
func ParseLoudnormOutput(text string) (float64, error) {
	match := loudnormJSONRe.FindString(text)
	if match == "" {
		return 0, errors.New("未找到 loudnorm 输出")
	}
	var raw struct {
		InputI string `json:"input_i"`
	}
	if err := json.Unmarshal([]byte(match), &raw); err != nil {
		return 0, err
	}
	v := strings.TrimSpace(raw.InputI)
	if v == "" || v == "-inf" || strings.EqualFold(v, "nan") {
		return 0, errors.New("响度分析没有有效结果（可能是静音文件）")
	}
	return strconv.ParseFloat(v, 64)
}
