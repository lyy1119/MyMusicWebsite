package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

type detectedMeta struct {
	Kind        string  `json:"kind"`
	Title       *string `json:"title"`
	Artist      *string `json:"artist"`
	Album       *string `json:"album"`
	ReleaseYear *int64  `json:"release_year"`
	TrackNo     *int64  `json:"track_no"`
	Genre       *string `json:"genre"`
	Quality     string  `json:"quality"`
	DurationMS  *int64  `json:"duration_ms"`
	BitrateKbps *int64  `json:"bitrate_kbps"`
	Codec       *string `json:"codec"`
	HasCover    bool    `json:"has_cover"`
	Source      string  `json:"source"`
}

// detectFile 汇总一次文件识别所需的全部信息：内嵌标签、文件名兜底、音质推断。
func (s *Server) detectFile(file store.File) detectedMeta {
	meta := detectedMeta{
		Kind:        media.KindFromProbe(file.Kind),
		DurationMS:  file.DurationMS,
		BitrateKbps: file.BitrateKbps,
		Codec:       file.Codec,
		Source:      "none",
	}

	abs, err := s.absMediaPath(file.StoragePath)
	if err == nil {
		if tags, ok := media.ReadTags(abs); ok {
			meta.Title = strOrNil(tags.Title)
			meta.Artist = strOrNil(tags.Artist)
			meta.Album = strOrNil(tags.Album)
			meta.Genre = strOrNil(tags.Genre)
			if tags.Year > 0 {
				y := int64(tags.Year)
				meta.ReleaseYear = &y
			}
			if tags.Track > 0 {
				n := int64(tags.Track)
				meta.TrackNo = &n
			}
			meta.HasCover = len(tags.Picture) > 0
			if ok {
				meta.Source = "tag"
			}
		}
	}
	if meta.Title == nil {
		name := ""
		if file.OriginalName != nil {
			name = *file.OriginalName
		}
		if title, artist := media.GuessFromFilename(name); title != "" {
			meta.Title = &title
			if artist != "" && meta.Artist == nil {
				meta.Artist = &artist
			}
			if meta.Source == "none" {
				meta.Source = "filename"
			}
		}
	}
	meta.Quality = inferQualityOf(file)
	return meta
}

func inferQualityOf(f store.File) string {
	tier, _ := inferTierOf(f)
	return tier
}

// inferTierOf 按码率区间推断上传文件的音质档位；original=true 表示码率没落在任何区间，
// 取了相邻更低档并标记为「原声」。
func inferTierOf(f store.File) (tier string, original bool) {
	var bitrate, bits, sampleRate int64
	if f.BitrateKbps != nil {
		bitrate = *f.BitrateKbps
	}
	if f.BitsPerSample != nil {
		bits = *f.BitsPerSample
	}
	if f.SampleRate != nil {
		sampleRate = *f.SampleRate
	}
	codec := ""
	if f.Codec != nil {
		codec = *f.Codec
	}
	return media.InferAudioTier(codec, bitrate, bits, sampleRate)
}

// handlePreviewEntry 只做识别、不落库，供前端预填表单。
func (s *Server) handlePreviewEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileID string `json:"file_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	file, ok := s.ownedFile(w, r, body.FileID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"file":     file,
		"detected": s.detectFile(file),
	})
}

type createEntryRequest struct {
	FileID       string `json:"file_id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Artist       string `json:"artist"`
	Album        string `json:"album"`
	Genre        string `json:"genre"`
	Description  string `json:"description"`
	TrackNo      *int64 `json:"track_no"`
	ReleaseYear  *int64 `json:"release_year"`
	Visibility   string `json:"visibility"`
	Quality      string `json:"quality"`
	CoverFileID  string `json:"cover_file_id"`
	LyricsFileID string `json:"lyrics_file_id"`
	ExtractAudio *bool  `json:"extract_audio"`
	AudioOnly    bool   `json:"audio_only"`
}

// handleCreateEntry 创建媒资条目：自动识别元数据 + 挂主音轨/MV + 封面 + 歌词。
func (s *Server) handleCreateEntry(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body createEntryRequest
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}

	file, ok := s.ownedFile(w, r, body.FileID)
	if !ok {
		return
	}
	// 只有音视频能建条目：歌词/图片应走歌词库或作为封面/歌词关联
	if file.Kind != "audio" && file.Kind != "video" {
		writeProblem(w, http.StatusUnprocessableEntity, "不能创建条目",
			"该文件是歌词/图片或其它类型；歌词请到「歌词库」登记，封面请在编辑条目时指定")
		return
	}

	detected := s.detectFile(file)

	kind := firstNonEmpty(body.Kind, detected.Kind)
	if kind != "song" && kind != "mv" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "kind 只能是 song 或 mv")
		return
	}
	title := strings.TrimSpace(firstNonEmpty(body.Title, derefStr(detected.Title)))
	if title == "" {
		title = "未命名条目"
	}
	// 默认公开共享（可再改为仅用户 / 私人）
	visibility := firstNonEmpty(body.Visibility, "global")
	if visibility != "private" && visibility != "shared" && visibility != "global" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 取值不合法")
		return
	}
	quality := firstNonEmpty(body.Quality, detected.Quality)
	if media.TierIndex(quality) < 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "quality 取值不合法")
		return
	}
	rels := []store.NewRelation{{FileID: file.ID, Role: "audio", IsPrimary: true, Source: "upload"}}
	if kind == "mv" || file.Kind == "video" {
		// MV 本身作为 video 关联；音频由下面 ffmpeg 抽出后追加
		rels[0] = store.NewRelation{FileID: file.ID, Role: "video", IsPrimary: true, Source: "upload"}
	}
	entry := store.Entry{
		ID: uuid.NewString(), Kind: kind, Title: title,
		Artist:      pickPtr(body.Artist, detected.Artist),
		Album:       pickPtr(body.Album, detected.Album),
		Genre:       pickPtr(body.Genre, detected.Genre),
		Description: strOrNil(body.Description),
		TrackNo:     pickInt(body.TrackNo, detected.TrackNo),
		ReleaseYear: pickInt(body.ReleaseYear, detected.ReleaseYear),
		OwnerID:     user.ID, Visibility: visibility, Status: "ready",
	}

	// 输入音质只决定派生阶梯，源音轨仅保留原声下载标记。
	if rels[0].Role == "audio" {
		rels[0].Quality = "original"
		rels[0].OriginalQuality = true
	}

	// 仅保留音频时仍用原视频生成封面，主文件在建条目前切换为音轨。
	var splitAudioFile *store.File
	if body.AudioOnly && (file.Kind != "video" || (body.ExtractAudio != nil && !*body.ExtractAudio)) {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "仅保留音频需要视频源且不能关闭音频分离")
		return
	}
	if rels[0].Role == "video" && (body.ExtractAudio == nil || *body.ExtractAudio) {
		audioFile, err := s.extractAudioFromVideo(r, file, user.ID)
		if err == nil {
			splitAudioFile = &audioFile
		} else if body.AudioOnly {
			s.log.Warn("视频抽音轨失败", "file", file.ID, "err", err)
			writeProblem(w, http.StatusUnprocessableEntity, "音频分离失败", "请检查视频是否包含音轨及服务器 FFmpeg 配置")
			return
		} else {
			s.log.Warn("视频抽音轨失败，仅入库 MV", "file", file.ID, "err", err)
		}
	}

	// 封面：优先显式上传的图片，其次内嵌封面
	coverImages, err := s.resolveCover(r, user.ID, body.CoverFileID, file, detected.HasCover)
	if err != nil {
		s.log.Warn("封面处理失败，跳过封面", "entry_title", title, "err", err)
	}
	// MV 没有显式封面也没有内嵌封面时，用视频首帧裁剪成 1:1 作为封面
	if len(coverImages) == 0 && (kind == "mv" || file.Kind == "video") {
		if generated, err := s.videoCoverRelations(r.Context(), user.ID, file); err == nil {
			coverImages = generated
		} else {
			s.log.Warn("视频首帧封面生成失败", "file", file.ID, "err", err)
		}
	}
	rels = append(rels, coverImages...)

	// 歌词
	if body.LyricsFileID != "" {
		lyrics, ok := s.ownedFile(w, r, body.LyricsFileID)
		if !ok {
			return
		}
		rels = append(rels, store.NewRelation{FileID: lyrics.ID, Role: "lyrics", Source: "upload"})
	}

	if body.AudioOnly {
		file = *splitAudioFile
		splitAudioFile = nil
		kind, entry.Kind = "song", "song"
		quality, _ = inferTierOf(file)
		rels[0] = store.NewRelation{FileID: file.ID, Role: "audio", Quality: "original",
			IsPrimary: true, Source: "extracted", OriginalQuality: true}
	}

	created, err := s.store.CreateEntry(r.Context(), entry, rels)
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "条目冲突", "同一音质已存在关联，请先删除旧条目")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "创建失败", err.Error())
		return
	}
	// 上传后按音质阶梯或视频清晰度入队。
	// 全部在后台 worker 里跑，播放端不需要等待、也不做「正在转码」提示。
	// 管理后台的「自动转码」开关关掉后就不再自动入队（可手动重新转码）。
	autoTranscode := s.autoTranscodeEnabled(r)
	if autoTranscode && kind == "song" && rels[0].Role == "audio" {
		// 包含同档播放副本。
		s.enqueueAudioLadder(r.Context(), created.ID, file.ID, quality, false)
	}
	if autoTranscode && kind == "mv" {
		s.enqueueVideoLadder(r.Context(), created.ID, file.ID, false)
	}

	// 声音平衡：初次导入按「原文件」在后台计算增益（不阻塞请求，也不受自动转码开关影响）
	s.scheduleGainForSource(created.ID, file.ID)

	// 把抽出的音频建成独立歌曲条目（封面/歌词复用同一批文件）
	var audioEntry map[string]any
	if splitAudioFile != nil {
		splitTier, _ := inferTierOf(*splitAudioFile)
		songRels := []store.NewRelation{{FileID: splitAudioFile.ID, Role: "audio", Quality: "original",
			IsPrimary: true, Source: "extracted", OriginalQuality: true}}
		songRels = append(songRels, coverImages...)
		if body.LyricsFileID != "" {
			for _, rel := range rels {
				if rel.Role == "lyrics" {
					songRels = append(songRels, rel)
				}
			}
		}
		songEntry := entry
		songEntry.ID = uuid.NewString()
		songEntry.Kind = "song"
		if createdSong, err := s.store.CreateEntry(r.Context(), songEntry, songRels); err == nil {
			audioEntry = s.entryView(createdSong)
			if autoTranscode {
				s.enqueueAudioLadder(r.Context(), createdSong.ID, splitAudioFile.ID, splitTier, false)
			}
			s.scheduleGainForSource(createdSong.ID, splitAudioFile.ID)
		} else {
			s.log.Warn("拆分音频条目失败", "entry", created.ID, "err", err)
		}
	}

	s.store.InsertAudit(r.Context(), user.ID, "media.create", "media_entry", created.ID,
		map[string]any{"title": created.Title, "kind": created.Kind, "source": detected.Source},
		clientIP(r), r.UserAgent())
	resp := s.entryView(created)
	if audioEntry != nil {
		resp["audio_entry"] = audioEntry
	}
	writeJSON(w, http.StatusCreated, resp)
}

// resolveCover 生成三种尺寸的封面文件并返回关联。
func (s *Server) resolveCover(r *http.Request, ownerID, coverFileID string, audio store.File, hasEmbedded bool) ([]store.NewRelation, error) {
	var raw []byte

	if coverFileID != "" {
		img, err := s.store.GetFile(r.Context(), coverFileID)
		if err != nil {
			return nil, fmt.Errorf("封面文件不存在: %w", err)
		}
		data, err := os.ReadFile(filepath.Join(s.cfg.MediaRoot, img.StoragePath))
		if err != nil {
			return nil, err
		}
		raw = data
	} else if hasEmbedded {
		abs, err := s.absMediaPath(audio.StoragePath)
		if err != nil {
			return nil, err
		}
		tags, ok := media.ReadTags(abs)
		if !ok || len(tags.Picture) == 0 {
			return nil, nil
		}
		raw = tags.Picture
	} else {
		return nil, nil
	}

	return s.coverRelationsFromRaw(r.Context(), ownerID, raw, "extracted")
}

// extractAudioFromVideo 用 ffmpeg 抽出音频，落盘并入库。
func (s *Server) extractAudioFromVideo(r *http.Request, video store.File, ownerID string) (store.File, error) {
	src, err := s.absMediaPath(video.StoragePath)
	if err != nil {
		return store.File{}, err
	}
	tmp, err := os.CreateTemp(s.uploadTmp, "extract-*.m4a")
	if err != nil {
		return store.File{}, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	if err := media.ExtractAudio(r.Context(), src, tmpPath); err != nil {
		return store.File{}, err
	}
	return s.registerGeneratedPathCtx(r.Context(), ownerID, "audio.m4a", tmpPath, "audio/mp4", "audio")
}

func pickPtr(explicit string, detected *string) *string {
	if strings.TrimSpace(explicit) != "" {
		return strOrNil(explicit)
	}
	return detected
}

func pickInt(explicit *int64, detected *int64) *int64 {
	if explicit != nil {
		return explicit
	}
	return detected
}
