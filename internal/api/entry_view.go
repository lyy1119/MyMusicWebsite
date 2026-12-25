package api

import (
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// entryMetadata 仅包含 API 与分享卡片共用的描述字段。
// 分享页无需构建下载选项，也不会接触 API 视图中的管理字段。
type entryMetadata struct {
	ID, Kind, Title string
	Artist, Album   *string
	DurationMS      *int64
}

func newEntryMetadata(e store.Entry) entryMetadata {
	return entryMetadata{
		ID: e.ID, Kind: e.Kind, Title: e.Title,
		Artist: e.Artist, Album: e.Album, DurationMS: e.DurationMS(),
	}
}

func (entry entryMetadata) seo(base, urlPath string) seoMetadata {
	meta := seoMetadata{
		Title:      entry.Title,
		Kind:       entry.Kind,
		Canonical:  base + urlPath,
		ImageURL:   base + "/api/media/entries/" + entry.ID + "/cover?size=large",
		ImageSmall: base + "/api/media/entries/" + entry.ID + "/cover?size=small",
	}
	if entry.DurationMS != nil {
		meta.DurationSec = *entry.DurationMS / 1000
	}
	if entry.Artist != nil {
		meta.Artist = *entry.Artist
	}
	if entry.Album != nil {
		meta.Album = *entry.Album
	}

	parts := make([]string, 0, 5)
	if meta.Artist != "" {
		parts = append(parts, meta.Artist)
	}
	if meta.Album != "" {
		parts = append(parts, "专辑《"+meta.Album+"》")
	}
	if meta.Kind == "mv" {
		parts = append(parts, "MV")
	}
	if meta.DurationSec > 0 {
		parts = append(parts, formatDurationCN(meta.DurationSec))
	}
	meta.Description = entry.Title
	if len(parts) > 0 {
		meta.Description += " - " + strings.Join(parts, " · ")
	}
	meta.Description += "｜个人音乐站"
	return meta
}

// entryView 把数据库模型转成前端契约：摘要字段 + relations，并派生 qualities/has_mv/cover_url。
func (s *Server) entryView(e store.Entry) map[string]any {
	meta := newEntryMetadata(e)
	hls := map[string]string{}
	qualities := make([]string, 0, 7)
	qualitySeen := make(map[string]bool, 7)

	hasMV := false
	var coverPath string
	hasWebVideo := false
	// 画质标记：取所有视频关联里最高的高度，映射成 1080p/720p/480p 之类
	maxVideoHeight := int64(0)
	// 原始视频文件（video 关联）：是否浏览器可直接播放、自身高度
	var sourcePlayable bool
	var sourceHeight int64
	hasWebVideo720 := false
	hasWebVideoLow := false
	hasWebAudio := false
	hasCover := false
	var lyricsFileID any
	for _, rel := range e.Relations {
		if rel.StreamID != "" && rel.Source == "transcoded" {
			if key := streamVariant(rel); key != "" {
				hls[key] = rel.StreamID
			}
		}
		switch rel.Role {
		case "video_web":
			hasWebVideo = true
			if rel.File.Height != nil && *rel.File.Height > maxVideoHeight {
				maxVideoHeight = *rel.File.Height
			}
		case "video_web_720":
			hasWebVideo720 = true
			if rel.File.Height != nil && *rel.File.Height > maxVideoHeight {
				maxVideoHeight = *rel.File.Height
			}
		case "video_web_low":
			hasWebVideoLow = true
			if rel.File.Height != nil && *rel.File.Height > maxVideoHeight {
				maxVideoHeight = *rel.File.Height
			}
		case "lyrics":
			lyricsFileID = rel.File.ID
		case "cover_large":
			hasCover = true
			coverPath = rel.File.StoragePath
		case "audio":
			if rel.Source == "transcoded" {
				hasWebAudio = true
			}
			if rel.Source != "transcoded" {
				continue
			}
			if rel.Quality != nil {
				if !qualitySeen[*rel.Quality] {
					qualitySeen[*rel.Quality] = true
					qualities = append(qualities, *rel.Quality)
				}
			}
		case "video":
			hasMV = true
			if rel.File.Height != nil {
				sourceHeight = *rel.File.Height
				if sourceHeight > maxVideoHeight {
					maxVideoHeight = sourceHeight
				}
			}
			sourcePlayable = videoFilePlayable(rel.File)
		}
	}
	var coverURL any
	if coverPath != "" {
		coverURL = "/api/media/entries/" + e.ID + "/cover?size=large"
	}

	// 单歌曲多 MV：linked_mvs 为挂载列表，linked_mv_id / linked_mv_ids 保留兼容
	linkedIDs := linkedMVIDs(e)
	var primaryMV any = e.LinkedMVEntryID
	if len(linkedIDs) > 0 {
		primaryMV = linkedIDs[0]
	}

	return map[string]any{
		"id": meta.ID, "kind": meta.Kind, "title": meta.Title, "artist": meta.Artist, "album": meta.Album,
		"duration_ms": meta.DurationMS,
		"track_no":    e.TrackNo, "release_year": e.ReleaseYear, "genre": e.Genre,
		"description": e.Description, "admin_note": e.AdminNote,
		"owner_id": e.OwnerID, "visibility": e.Visibility, "status": e.Status,
		"play_count": e.PlayCount, "qualities": qualities, "hls": hls, "hls_enabled": s.hlsEnabled.Load(), "has_mv": hasMV, "gain": e.Gain,
		"has_web_video": hasWebVideo, "has_web_video_720": hasWebVideo720,
		"video_max_height": maxVideoHeight, "video_label": videoQualityLabel(maxVideoHeight),
		// 原始文件能否在浏览器直接播放（决定是否提供「原画」档），以及它自己的分辨率
		"has_original_video":   hasMV && sourcePlayable,
		"original_video_label": videoQualityLabel(sourceHeight),
		"has_web_video_low":    hasWebVideoLow,
		"has_web_audio":        hasWebAudio,
		"linked_mv_id":         primaryMV,
		"linked_mv_ids":        linkedIDs,
		"linked_mvs":           linkedMVsPayload(e),
		"linked_audio_id":      e.LinkedAudioEntryID,
		"lyrics_file_id":       lyricsFileID, "has_cover": hasCover,
		"cover_url": coverURL, "created_at": e.CreatedAt, "updated_at": e.UpdatedAt,
		"relations": e.Relations,
		// 下载：是否开放由上传者控制；开放时给出各码位文件供前端列成菜单
		"downloadable":     e.Downloadable,
		"download_options": downloadOptions(e),
		// 画质白名单：null 表示不限制；存在时前端只能在这些档位里切换
		"allowed_qualities": allowedQualitiesForView(e),
	}
}

// linkedMVIDs 取挂载的 MV id 列表。
func linkedMVIDs(e store.Entry) []string {
	out := make([]string, 0, len(e.LinkedMVs))
	for _, mv := range e.LinkedMVs {
		out = append(out, mv.ID)
	}
	return out
}

// linkedMVsPayload 生成挂载列表的前端视图，供媒体摘要和独立列表接口复用。
func linkedMVsPayload(e store.Entry) []map[string]any {
	out := make([]map[string]any, 0, len(e.LinkedMVs))
	for _, mv := range e.LinkedMVs {
		out = append(out, map[string]any{
			"id": mv.ID, "title": mv.Title, "artist": mv.Artist,
			"duration_ms": mv.DurationMS, "has_cover": mv.HasCover,
			"video_label": videoQualityLabel(mv.MaxVideoHeight),
			"cover_url":   "/api/media/entries/" + mv.ID + "/cover?size=medium",
		})
	}
	return out
}
