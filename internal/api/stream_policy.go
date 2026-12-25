package api

import (
	"math"
	"net"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
	"github.com/lyy1119/MyMusicWebsite/internal/stream"
)

const (
	audioBurst = "stream_audio_burst_seconds"
	videoBurst = "stream_video_burst_seconds"
	audioRate  = "stream_audio_rate"
	videoRate  = "stream_video_rate"
)

// 管理端写入和播放端读取使用同一组边界。旧数据缺失或损坏时保留原始传输行为。
func validStreamNumber(key string, v any) bool {
	n, ok := asFloat(v)
	if !ok {
		return false
	}
	switch key {
	case audioBurst, videoBurst:
		return n >= 1 && n <= 60 && n == math.Trunc(n)
	case audioRate, videoRate:
		return n >= 1 && n <= 5
	}
	return false
}

func streamPolicy(settings map[string]any, file store.File, size int64) stream.Policy {
	if settings["stream_limit_enabled"] != true || size <= 0 {
		return stream.Policy{}
	}
	burst, rate := audioBurst, audioRate
	if file.Kind == "video" {
		burst, rate = videoBurst, videoRate
	}
	if !validStreamNumber(burst, settings[burst]) || !validStreamNumber(rate, settings[rate]) {
		return stream.Policy{}
	}
	seconds, _ := asFloat(settings[burst])
	factor, _ := asFloat(settings[rate])
	// 取实际选中文件的平均字节率，包含容器和视频内的音轨。
	var bps float64
	switch {
	case file.DurationMS != nil && *file.DurationMS > 0:
		bps = float64(size) * 1000 / float64(*file.DurationMS)
	case file.BitrateKbps != nil && *file.BitrateKbps > 0:
		bps = float64(*file.BitrateKbps) * 125
	default:
		return stream.Policy{}
	}
	return stream.Policy{Burst: seconds * bps, BytesPerSecond: factor * bps}
}

// 播放标识仅隔离不同播放器的预读额度，不参与鉴权，不保存 URL 或访问令牌。
func streamKey(r *http.Request, fileID string) string {
	viewer := "guest"
	if user := userFrom(r); user != nil {
		viewer = "user:" + user.ID
	}
	client := r.URL.Query().Get("player_id")
	if _, err := uuid.Parse(client); err != nil {
		if claims := claimsFrom(r); claims != nil && claims.ID != "" {
			client = "session:" + claims.ID
		} else {
			host := clientIP(r)
			if ip, _, err := net.SplitHostPort(host); err == nil {
				host = ip
			}
			client = "ip:" + net.ParseIP(strings.TrimSpace(host)).String()
		}
	}
	return viewer + "|" + client + "|" + fileID
}
