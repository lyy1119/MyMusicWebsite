package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// maxEntryFileBytes 生成文件的兜底大小上限（封面、抽出的音轨）。
const maxEntryFileBytes = 2 << 30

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
	if !validQuality(quality) {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "quality 取值不合法")
		return
	}
	rels := []store.NewRelation{{FileID: file.ID, Role: "audio", IsPrimary: true, Source: "upload"}}
	if kind == "mv" || file.Kind == "video" {
		// MV 本身作为 video 关联；音频由下面 ffmpeg 抽出后追加
		rels[0] = store.NewRelation{FileID: file.ID, Role: "video", IsPrimary: true, Source: "upload"}
	}
	// 原声标记：上传的音频码率没落在任何档位区间时，取相邻更低档并标记为原声
	originalQuality := false
	if rels[0].Role == "audio" && body.Quality == "" {
		if _, orig := inferTierOf(file); orig {
			originalQuality = true
		}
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

	// 主音轨：音频文件直接挂 audio + 推断音质
	if rels[0].Role == "audio" {
		rels[0].Quality = quality
		rels[0].OriginalQuality = originalQuality
	}

	// 视频：抽出音频后**单独**建一个歌曲条目（两者互不关联），
	// 抽出来的音频视作独立作品，可以各自归属、各自进歌单。
	var splitAudioFile *store.File
	if rels[0].Role == "video" && (body.ExtractAudio == nil || *body.ExtractAudio) {
		if media.FFmpegAvailable() {
			if audioFile, err := s.extractAudioFromVideo(r, file, user.ID); err == nil {
				splitAudioFile = &audioFile
			} else {
				s.log.Warn("视频抽音轨失败，仅入库 MV", "file", file.ID, "err", err)
			}
		} else {
			s.log.Warn("未安装 ffmpeg，跳过视频抽音轨", "file", file.ID)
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

	created, err := s.store.CreateEntry(r.Context(), entry, rels)
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "条目冲突", "同一音质已存在关联，请先删除旧条目")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "创建失败", err.Error())
		return
	}
	// 上传即入队转码：无损/Hi-Res 生成 AAC 两档，视频生成两档清晰度。
	// 全部在后台 worker 里跑，播放端不需要等待、也不做「正在转码」提示。
	// 管理后台的「自动转码」开关关掉后就不再自动入队（可手动重新转码）。
	autoTranscode := s.autoTranscodeEnabled(r)
	if autoTranscode && kind == "song" && rels[0].Role == "audio" {
		// 只转码严格更低的档位；Hi-Res 源再转一个 1500kbps 的 Hi-Res
		s.enqueueAudioLadder(r.Context(), created.ID, file.ID, quality, false, isFlacSource(file))
	}
	if autoTranscode && kind == "mv" {
		s.enqueueTranscode(r.Context(), created.ID, file.ID, "video_web", "video_web_720", "video_web_low")
	}

	// 声音平衡：初次导入按「原文件」在后台计算增益（不阻塞请求，也不受自动转码开关影响）
	s.scheduleGainForSource(created.ID, file.ID)

	// 把抽出的音频建成独立歌曲条目（封面/歌词复用同一批文件）
	var audioEntry map[string]any
	if splitAudioFile != nil {
		splitTier, splitOriginal := inferTierOf(*splitAudioFile)
		songRels := []store.NewRelation{{FileID: splitAudioFile.ID, Role: "audio", Quality: splitTier,
			IsPrimary: true, Source: "extracted", OriginalQuality: splitOriginal}}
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
				s.enqueueAudioLadder(r.Context(), createdSong.ID, splitAudioFile.ID, splitTier, false, isFlacSource(*splitAudioFile))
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

// resolveCover 生成两种尺寸的封面文件并返回关联。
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

	img, _, err := media.DecodeImage(raw)
	if err != nil {
		return nil, fmt.Errorf("封面解码失败: %w", err)
	}
	large, err := media.RenderCover(img, media.CoverLargeSize)
	if err != nil {
		return nil, err
	}
	medium, err := media.RenderCover(img, media.CoverMediumSize)
	if err != nil {
		return nil, err
	}
	small, err := media.RenderCover(img, media.CoverSmallSize)
	if err != nil {
		return nil, err
	}

	largeFile, err := s.registerGeneratedBytes(r, ownerID, "cover_large"+large.Ext, large.Data, large.MIME)
	if err != nil {
		return nil, err
	}
	mediumFile, err := s.registerGeneratedBytes(r, ownerID, "cover_medium"+medium.Ext, medium.Data, medium.MIME)
	if err != nil {
		return nil, err
	}
	smallFile, err := s.registerGeneratedBytes(r, ownerID, "cover_small"+small.Ext, small.Data, small.MIME)
	if err != nil {
		return nil, err
	}
	return []store.NewRelation{
		{FileID: largeFile.ID, Role: "cover_large", Source: "extracted"},
		{FileID: mediumFile.ID, Role: "cover_medium", Source: "extracted"},
		{FileID: smallFile.ID, Role: "cover_small", Source: "extracted"},
	}, nil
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
	return s.registerGeneratedPath(r, ownerID, "audio.m4a", tmpPath, "audio/mp4", "audio")
}

// registerGeneratedBytes 把内存中的生成物（封面）落成物理文件并入库。
func (s *Server) registerGeneratedBytes(r *http.Request, ownerID, name string, data []byte, mimeType string) (store.File, error) {
	if int64(len(data)) > maxEntryFileBytes {
		return store.File{}, fmt.Errorf("生成文件过大")
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	if existing, err := s.store.GetFileBySHA(r.Context(), sha); err == nil {
		return existing, nil
	}
	ext := strings.ToLower(filepath.Ext(name))
	rel := media.ContentPath(sha, ext)
	dest := filepath.Join(s.cfg.MediaRoot, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return store.File{}, err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return store.File{}, err
	}
	return s.insertGeneratedFile(r, ownerID, name, mimeType, media.KindFor(name, mimeType), rel, int64(len(data)), sha)
}

// registerGeneratedPath 把磁盘上的生成物（抽出的音轨）落成物理文件并入库。
func (s *Server) registerGeneratedPath(r *http.Request, ownerID, name, srcPath, mimeType, kind string) (store.File, error) {
	sha, size, err := media.HashFile(srcPath)
	if err != nil {
		return store.File{}, err
	}
	if existing, err := s.store.GetFileBySHA(r.Context(), sha); err == nil {
		return existing, nil
	}
	rel := media.ContentPath(sha, strings.ToLower(filepath.Ext(name)))
	dest := filepath.Join(s.cfg.MediaRoot, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return store.File{}, err
	}
	if err := os.Rename(srcPath, dest); err != nil {
		if err := copyFile(srcPath, dest); err != nil {
			return store.File{}, err
		}
	}
	return s.insertGeneratedFile(r, ownerID, name, mimeType, kind, rel, size, sha)
}

func (s *Server) insertGeneratedFile(r *http.Request, ownerID, name, mimeType, kind, rel string, size int64, sha string) (store.File, error) {
	owner := ownerID
	f := store.File{
		ID: uuid.NewString(), SHA256: sha, SizeBytes: size, MimeType: mimeType,
		Kind: kind, StoragePath: rel, OriginalName: &name, UploadedBy: &owner,
	}
	if f.Kind == "image" || f.Kind == "audio" {
		if probe, err := media.ProbeFile(r.Context(), filepath.Join(s.cfg.MediaRoot, rel)); err == nil {
			f.DurationMS, f.BitrateKbps, f.Codec = probe.DurationMS, probe.BitrateKbps, probe.Codec
			f.SampleRate, f.BitsPerSample, f.Channels = probe.SampleRate, probe.BitsPerSample, probe.Channels
			f.Width, f.Height = probe.Width, probe.Height
		}
	}
	return s.store.CreateFile(r.Context(), f)
}

// ---------------------------------------------------------------- 查询 / 修改 / 删除

func (s *Server) handleListEntries(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	page, size := pagination(r, 20)
	q := r.URL.Query()
	entries, total, err := s.store.ListEntries(r.Context(), store.EntryFilter{
		Query: q.Get("q"), Kind: q.Get("kind"), Visibility: q.Get("visibility"),
		OwnerID: q.Get("owner_id"), Sort: q.Get("sort"),
		Page: page, PageSize: size,
		ViewerID: user.ID, ViewerIsAdmin: user.Role == "admin",
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	items := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		items = append(items, s.entryView(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": page, "page_size": size,
	})
}

func (s *Server) handleGetEntry(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && e.DeletedAt != nil) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if err := s.checkEntryVisible(r.Context(), userFrom(r), e); err != nil {
		status := http.StatusForbidden
		if userFrom(r) == nil {
			status = http.StatusUnauthorized
		}
		writeProblem(w, status, "无法查看", err.Error())
		return
	}
	view := s.entryView(e)
	if lyric, err := s.store.LyricOfEntry(r.Context(), e.ID); err == nil {
		view["lyrics"] = lyric
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleUpdateEntry(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	id := r.PathValue("id")
	current, err := s.store.GetEntry(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if current.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能修改自己的条目")
		return
	}

	var body struct {
		OwnerID          *string `json:"owner_id"`
		Title            *string `json:"title"`
		Artist           *string `json:"artist"`
		Album            *string `json:"album"`
		Genre            *string `json:"genre"`
		Description      *string `json:"description"`
		AdminNote        *string `json:"admin_note"`
		Visibility       *string `json:"visibility"`
		Downloadable     *bool   `json:"downloadable"`
		TrackNo          *int64  `json:"track_no"`
		ReleaseYear      *int64  `json:"release_year"`
		LyricsID         *string `json:"lyrics_id"`
		LinkedEntryID    *string `json:"linked_entry_id"`
		CoverFileID      *string `json:"cover_file_id"`
		CoverFromEntryID *string `json:"cover_from_entry_id"`
		// AllowedQualities 画质白名单：{"audio":[...],"video":[...]}
		// 传 null 表示清除限制（恢复全部允许）
		AllowedQualities *map[string][]string `json:"allowed_qualities"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if body.Visibility != nil && *body.Visibility != "private" && *body.Visibility != "shared" && *body.Visibility != "global" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 取值不合法")
		return
	}
	if body.AdminNote != nil && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "管理员备注仅管理员可改")
		return
	}
	// 把条目分配给某个用户（转移归属）只有管理员可以做
	if body.OwnerID != nil {
		if user.Role != "admin" {
			writeProblem(w, http.StatusForbidden, "无权限", "只有管理员可以转移条目归属")
			return
		}
		if _, err := s.store.GetUser(r.Context(), *body.OwnerID); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "目标用户不存在")
			return
		}
	}

	// 画质白名单：严格校验取值，防止写入未知档位
	var allowedQualitiesJSON *string
	if body.AllowedQualities != nil {
		encoded, msg := validateAllowedQualities(*body.AllowedQualities)
		if msg != "" {
			writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", msg)
			return
		}
		// 传空对象 {} 表示清除限制（恢复全部允许）
		if encoded == "{}" {
			encoded = ""
		}
		allowedQualitiesJSON = &encoded
	}

	// 封面：取用另一个可见条目的封面（不复制文件，直接复用同一份，引用计数 +1）
	if body.CoverFromEntryID != nil {
		if err := s.adoptCoverFromEntry(r, id, *body.CoverFromEntryID, userFrom(r)); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "封面设置失败", err.Error())
			return
		}
	}

	// 封面：替换成指定图片（空字符串表示移除）。大图/小图都按 sha256 去重入库。
	if body.CoverFileID != nil {
		if err := s.replaceCover(r, id, current.OwnerID, *body.CoverFileID); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "封面更新失败", err.Error())
			return
		}
	}

	// 歌词：替换为该歌词文件（空字符串表示解除）
	if body.LyricsID != nil {
		if *body.LyricsID == "" {
			if err := s.replaceLyrics(r, id, ""); err != nil {
				writeProblem(w, http.StatusInternalServerError, "解除歌词失败", err.Error())
				return
			}
		} else {
			lyric, err := s.store.GetLyric(r.Context(), *body.LyricsID)
			if errors.Is(err, store.ErrNotFound) {
				writeProblem(w, http.StatusUnprocessableEntity, "歌词不存在", "")
				return
			}
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "查询歌词失败", err.Error())
				return
			}
			if lyric.OwnerID != user.ID && lyric.Visibility != "public" && user.Role != "admin" {
				writeProblem(w, http.StatusForbidden, "无权限", "只能使用自己的歌词或公开歌词")
				return
			}
			if err := s.replaceLyrics(r, id, lyric.FileID); err != nil {
				writeProblem(w, http.StatusInternalServerError, "设置歌词失败", err.Error())
				return
			}
		}
	}

	// 歌曲 ↔ MV 关联
	if body.LinkedEntryID != nil {
		if *body.LinkedEntryID == "" {
			if current.Kind == "song" {
				// 单歌曲多 MV：清空全部挂载
				if err := s.store.SetSongMVs(r.Context(), id, nil); err != nil {
					writeProblem(w, http.StatusInternalServerError, "解除关联失败", err.Error())
					return
				}
			} else if current.Kind == "mv" {
				// MV 解除与所有歌曲的挂载（一张 MV 只归属一首歌）
				songs, err := s.store.SongIDsForMV(r.Context(), id)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "解除关联失败", err.Error())
					return
				}
				for _, songID := range songs {
					if err := s.store.UnlinkEntryMV(r.Context(), songID, id); err != nil {
						writeProblem(w, http.StatusInternalServerError, "解除关联失败", err.Error())
						return
					}
				}
			}
		} else {
			target, err := s.store.GetEntry(r.Context(), *body.LinkedEntryID)
			if errors.Is(err, store.ErrNotFound) {
				writeProblem(w, http.StatusUnprocessableEntity, "目标条目不存在", "")
				return
			}
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
				return
			}
			if current.Kind == target.Kind || (current.Kind != "mv" && current.Kind != "song") {
				writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "只能在歌曲与 MV 之间建立关联")
				return
			}
			if current.Kind == "song" {
				// 旧接口语义：覆盖式设置（只有这一首 MV）
				if err := s.store.SetSongMVs(r.Context(), current.ID, []string{target.ID}); err != nil {
					writeProblem(w, http.StatusInternalServerError, "建立关联失败", err.Error())
					return
				}
			} else {
				// MV → 歌曲：先把这张 MV 从其它歌曲上摘掉，再挂到目标歌曲
				songs, err := s.store.SongIDsForMV(r.Context(), current.ID)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "建立关联失败", err.Error())
					return
				}
				for _, songID := range songs {
					if songID == target.ID {
						continue
					}
					_ = s.store.UnlinkEntryMV(r.Context(), songID, current.ID)
				}
				if err := s.store.LinkEntryMV(r.Context(), target.ID, current.ID); err != nil {
					writeProblem(w, http.StatusInternalServerError, "建立关联失败", err.Error())
					return
				}
			}
		}
	}

	updated, err := s.store.UpdateEntry(r.Context(), id, store.EntryPatch{
		OwnerID: body.OwnerID,
		Title:   body.Title, Artist: body.Artist, Album: body.Album, Genre: body.Genre,
		Description: body.Description, AdminNote: body.AdminNote, Visibility: body.Visibility,
		Downloadable:     body.Downloadable,
		AllowedQualities: allowedQualitiesJSON,
		TrackNo:          body.TrackNo, ReleaseYear: body.ReleaseYear,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	detail := map[string]any{}
	if body.OwnerID != nil {
		detail["owner_from"] = current.OwnerID
		detail["owner_to"] = *body.OwnerID
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.update", "media_entry", id, detail, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	id := r.PathValue("id")
	current, err := s.store.GetEntry(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if current.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能删除自己的条目")
		return
	}
	if err := s.store.DeleteEntry(r.Context(), id); err != nil {
		writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.delete", "media_entry", id,
		map[string]any{"title": current.Title}, clientIP(r), r.UserAgent())
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- 播放与封面

// handleEntryCover 输出封面。
//
// 封面属于「描述性元数据」：社交平台的抓取器不会带登录态，若这里要求可见性，
// 分享链接的预览卡片就没有图。因此只要条目存在就允许取封面；
// 内容本身（音频/视频流、歌词）仍然按可见性严格校验。
func (s *Server) handleEntryCover(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if err != nil || e.DeletedAt != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	want := r.URL.Query().Get("size")
	// 缺失时按「medium → large → small」逐级回退；medium 缺失会即时从大图生成并入库
	fallbacks := map[string][]string{
		"small":  {"cover_small", "cover_medium", "cover_large"},
		"medium": {"cover_medium", "cover_large", "cover_small"},
		"large":  {"cover_large", "cover_medium", "cover_small"},
	}[want]
	if len(fallbacks) == 0 {
		fallbacks = []string{"cover_large", "cover_medium", "cover_small"}
	}
	// medium 是后加的档位：老条目的封面没有它，这里按需生成一次
	if want == "medium" && !hasCoverRole(e, "cover_medium") {
		if rel, err := s.ensureCoverMedium(r, e); err == nil && rel != nil {
			e.Relations = append(e.Relations, *rel)
		}
	}
	var target *store.File
	for _, role := range fallbacks {
		for i := range e.Relations {
			if e.Relations[i].Role == role {
				target = &e.Relations[i].File
				break
			}
		}
		if target != nil {
			break
		}
	}
	if target == nil {
		writeProblem(w, http.StatusNotFound, "没有封面", "")
		return
	}
	path, err := s.absMediaPath(target.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "封面路径异常", err.Error())
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", target.MimeType)
	// ?download=1：作为附件下载（文件名「标题 - 封面.ext」）
	if r.URL.Query().Get("download") == "1" {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
		if ext == "" {
			ext = "png"
		}
		w.Header().Set("Content-Disposition", contentDisposition(e.Title+" - 封面."+ext))
		w.Header().Set("Cache-Control", "private, max-age=0")
	}
	http.ServeFile(w, r, path)
}

// handleEntryStream 支持 Range 的音视频播放；quality 缺省取主音轨。
func (s *Server) handleEntryStream(w http.ResponseWriter, r *http.Request) {
	e, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err := s.checkEntryVisible(r.Context(), userFrom(r), e); err != nil {
		writeProblem(w, http.StatusForbidden, "无法播放", err.Error())
		return
	}
	wantKind := firstNonEmpty(r.URL.Query().Get("kind"), "audio")
	if wantKind != "audio" && wantKind != "video" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "kind 只能是 audio 或 video")
		return
	}
	wantQuality := normalizeQuality(wantKind, r.URL.Query().Get("quality"))

	// 上传者可以关掉某些画质：这里严格校验，绕不过去（直接改 URL 也一样）
	if wantQuality != "" && !entryAllowsQuality(e, wantKind, wantQuality) {
		writeProblem(w, http.StatusForbidden, "该画质已关闭",
			"上传者未开放这个画质，请换一档播放")
		return
	}
	restricted := kindRestricted(e, wantKind)

	// 视频选路：quality=fluent 取低码率网页版；其余优先网页通用版，最后回退原始文件
	roleWanted := "video"
	if wantKind == "video" {
		prefer := []string{"video_web", "video"}
		switch wantQuality {
		case "fluent", "low":
			prefer = []string{"video_web_low", "video_web_720", "video_web", "video"}
		case "medium", "720":
			prefer = []string{"video_web_720", "video_web", "video"}
		case "original":
			prefer = []string{"video"}
		}
		foundRole := false
		for _, role := range prefer {
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role != role {
					continue
				}
				// 「自动」档位也要遵守白名单：被关掉的档位直接跳过
				if restricted && !entryAllowsQuality(e, "video", relationQualityKey(rel)) {
					continue
				}
				roleWanted = role
				foundRole = true
				break
			}
			if foundRole {
				break
			}
		}
		if !foundRole {
			if restricted {
				writeProblem(w, http.StatusForbidden, "该画质已关闭",
					"上传者未开放任何可播放的清晰度")
				return
			}
			writeProblem(w, http.StatusNotFound, "没有可播放的视频文件", "")
			return
		}
	}

	// 音频：没指定音质时优先返回转码后的网页兜底版本（Chrome 对 24bit/96k FLAC 支持不稳），
	// 指定了 quality 才按用户要求取对应档位（比如 Firefox 想要原始无损）。
	if wantKind == "audio" && wantQuality == "" {
		// 默认优先 AAC 高品质（兼容性最好），其次 Ogg 无损、流畅，最后任意转码产物
		preferred := []string{"hq", "lossless_ogg", "fluent"}
		var webFallback *store.Relation
		for _, want := range preferred {
			// 被上传者关掉的档位不能作为「自动」的兜底
			if restricted && !entryAllowsQuality(e, "audio", want) {
				continue
			}
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role == "audio" && rel.Source == "transcoded" && derefStr(rel.Quality) == want {
					webFallback = rel
					break
				}
			}
			if webFallback != nil {
				break
			}
		}
		if webFallback == nil {
			for i := range e.Relations {
				rel := &e.Relations[i]
				if rel.Role != "audio" || rel.Source != "transcoded" {
					continue
				}
				if restricted && !entryAllowsQuality(e, "audio", relationQualityKey(rel)) {
					continue
				}
				webFallback = rel
				break
			}
		}
		if webFallback != nil {
			s.serveRelation(w, r, webFallback)
			return
		}
	}

	var chosen *store.Relation
	if wantKind == "audio" && wantQuality != "" {
		// 音频指定档位：精确匹配优先（同档既有原声又有转码产物时给转码产物）；
		// 没有该档位则回退到可用最高档，「原声」不参与默认选路（除非只有原声文件）。
		chosen = pickAudioRelation(e, wantQuality, restricted)
	} else {
		var fallback *store.Relation
		for i := range e.Relations {
			rel := &e.Relations[i]
			if wantKind == "audio" && rel.Role != "audio" {
				continue
			}
			if wantKind == "video" && rel.Role != roleWanted {
				continue
			}
			if restricted && !entryAllowsQuality(e, wantKind, relationQualityKey(rel)) {
				continue
			}
			if rel.Quality != nil && wantQuality != "" && *rel.Quality == wantQuality {
				chosen = rel
				break
			}
			if wantQuality == "" && rel.IsPrimary && chosen == nil {
				chosen = rel
			}
			if fallback == nil {
				fallback = rel
			}
		}
		if chosen == nil {
			chosen = fallback
		}
	}
	if chosen == nil {
		writeProblem(w, http.StatusNotFound, "没有可播放的文件", "")
		return
	}

	s.serveRelation(w, r, chosen)
}

// serveRelation 以 Range 方式输出关联文件。
func (s *Server) serveRelation(w http.ResponseWriter, r *http.Request, rel *store.Relation) {
	path, err := s.absMediaPath(rel.File.StoragePath)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "文件路径异常", err.Error())
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "文件已丢失", "")
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "读取失败", err.Error())
		return
	}
	w.Header().Set("Content-Type", normalizeServeMIME(rel.File.MimeType))
	if rel.Quality != nil {
		w.Header().Set("X-Quality-Used", *rel.Quality)
	}
	http.ServeContent(w, r, filepath.Base(path), stat.ModTime(), f)
}

// ---------------------------------------------------------------- 视图与工具

// entryView 把数据库模型转成前端契约：摘要字段 + relations，并派生 qualities/has_mv/cover_url。
func (s *Server) entryView(e store.Entry) map[string]any {
	qualities := make([]string, 0, 7)
	qualitySeen := make(map[string]bool, 7)
	hasAudioSource := false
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
				hasAudioSource = true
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
	// 原声（original）：每个有源音频文件的条目都多出这一档，指向上传/抽出的源文件
	if hasAudioSource && !qualitySeen["original"] {
		qualities = append(qualities, "original")
	}
	var coverURL any
	if coverPath != "" {
		coverURL = "/api/media/entries/" + e.ID + "/cover?size=large"
	}

	// 单歌曲多 MV：linked_mvs 为挂载列表，linked_mv_id / linked_mv_ids 保留兼容
	linkedMVs := make([]map[string]any, 0, len(e.LinkedMVs))
	linkedIDs := make([]string, 0, len(e.LinkedMVs))
	for _, mv := range e.LinkedMVs {
		linkedIDs = append(linkedIDs, mv.ID)
		item := map[string]any{
			"id": mv.ID, "title": mv.Title, "artist": mv.Artist,
			"duration_ms": mv.DurationMS, "has_cover": mv.HasCover,
			"video_label": videoQualityLabel(mv.MaxVideoHeight),
			"cover_url":   "/api/media/entries/" + mv.ID + "/cover?size=medium",
		}
		linkedMVs = append(linkedMVs, item)
	}
	var primaryMV any = e.LinkedMVEntryID
	if len(linkedIDs) > 0 {
		primaryMV = linkedIDs[0]
	}

	return map[string]any{
		"id": e.ID, "kind": e.Kind, "title": e.Title, "artist": e.Artist, "album": e.Album,
		"track_no": e.TrackNo, "release_year": e.ReleaseYear, "genre": e.Genre,
		"description": e.Description, "admin_note": e.AdminNote,
		"owner_id": e.OwnerID, "visibility": e.Visibility, "status": e.Status,
		"play_count": e.PlayCount, "qualities": qualities, "has_mv": hasMV, "gain": e.Gain,
		"has_web_video": hasWebVideo, "has_web_video_720": hasWebVideo720,
		"video_max_height": maxVideoHeight, "video_label": videoQualityLabel(maxVideoHeight),
		// 原始文件能否在浏览器直接播放（决定是否提供「原画」档），以及它自己的分辨率
		"has_original_video":   hasMV && sourcePlayable,
		"original_video_label": videoQualityLabel(sourceHeight),
		"has_web_video_low":    hasWebVideoLow,
		"has_web_audio":        hasWebAudio,
		"linked_mv_id":         primaryMV,
		"linked_mv_ids":        linkedIDs,
		"linked_mvs":           linkedMVs,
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

// ownedFile 校验文件存在且属于当前用户（管理员可操作任意文件）。
func (s *Server) ownedFile(w http.ResponseWriter, r *http.Request, fileID string) (store.File, bool) {
	if fileID == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "file_id 不能为空")
		return store.File{}, false
	}
	file, err := s.store.GetFile(r.Context(), fileID)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "文件不存在", "请先上传文件")
		return store.File{}, false
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询文件失败", err.Error())
		return store.File{}, false
	}
	user := userFrom(r)
	if user != nil && file.UploadedBy != nil && *file.UploadedBy != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "该文件不属于当前账号")
		return store.File{}, false
	}
	return file, true
}

// absMediaPath 把相对路径解析为 MEDIA_ROOT 下的绝对路径，并防止路径穿越。
func (s *Server) absMediaPath(rel string) (string, error) {
	root, err := filepath.Abs(s.cfg.MediaRoot)
	if err != nil {
		return "", err
	}
	full := filepath.Join(root, filepath.Clean("/"+rel))
	if !strings.HasPrefix(full, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("路径越界: %s", rel)
	}
	return full, nil
}

func validQuality(q string) bool {
	switch q {
	case "fluent", "hq", "lossless", "hires":
		return true
	}
	return false
}

func strOrNil(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := strings.TrimSpace(s)
	return &v
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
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

func (s *Server) transcodeVideoAsync(entryID string, video store.File) {
	if media.WebPlayableVideo(derefStr(video.Codec), video.MimeType) {
		return
	}
	ctx := context.Background()
	start := time.Now()

	src, err := s.absMediaPath(video.StoragePath)
	if err != nil {
		s.log.Warn("转码：源路径异常", "entry", entryID, "err", err)
		return
	}
	tmp, err := os.CreateTemp(s.uploadTmp, "webvideo-*.mp4")
	if err != nil {
		s.log.Warn("转码：创建临时文件失败", "err", err)
		return
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	if err := media.TranscodeVideo(ctx, src, tmpPath); err != nil {
		s.log.Warn("转码：失败，保留原始视频", "entry", entryID, "err", err)
		return
	}
	webFile, err := s.registerGeneratedPathCtx(ctx, s.generatedOwner(entryID), "video.mp4", tmpPath, "video/mp4", "video")
	if err != nil {
		s.log.Warn("转码：入库失败", "entry", entryID, "err", err)
		return
	}
	if err := s.store.AddRelation(ctx, entryID, store.NewRelation{
		FileID: webFile.ID, Role: "video_web", Source: "transcoded",
	}); err != nil && !errors.Is(err, store.ErrConflict) {
		s.log.Warn("转码：写入关联失败", "entry", entryID, "err", err)
		return
	}
	s.log.Info("转码完成", "entry", entryID, "size", webFile.SizeBytes, "dur_ms", time.Since(start).Milliseconds())
}

// generatedOwner 取条目所有者，用于生成文件归属。
func (s *Server) generatedOwner(entryID string) string {
	if e, err := s.store.GetEntry(context.Background(), entryID); err == nil {
		return e.OwnerID
	}
	return ""
}

// registerGeneratedPathCtx 是 registerGeneratedPath 的 context 版本，供后台任务使用。
func (s *Server) registerGeneratedPathCtx(ctx context.Context, ownerID, name, srcPath, mimeType, kind string) (store.File, error) {
	sha, size, err := media.HashFile(srcPath)
	if err != nil {
		return store.File{}, err
	}
	if existing, err := s.store.GetFileBySHA(ctx, sha); err == nil {
		return existing, nil
	}
	rel := media.ContentPath(sha, strings.ToLower(filepath.Ext(name)))
	dest := filepath.Join(s.cfg.MediaRoot, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return store.File{}, err
	}
	if err := os.Rename(srcPath, dest); err != nil {
		if err := copyFile(srcPath, dest); err != nil {
			return store.File{}, err
		}
	}
	owner := ownerID
	f := store.File{
		ID: uuid.NewString(), SHA256: sha, SizeBytes: size, MimeType: mimeType,
		Kind: kind, StoragePath: rel, OriginalName: &name, UploadedBy: &owner,
	}
	if probe, err := media.ProbeFile(ctx, filepath.Join(s.cfg.MediaRoot, rel)); err == nil {
		f.DurationMS, f.BitrateKbps, f.Codec = probe.DurationMS, probe.BitrateKbps, probe.Codec
		f.SampleRate, f.BitsPerSample, f.Channels = probe.SampleRate, probe.BitsPerSample, probe.Channels
		f.Width, f.Height = probe.Width, probe.Height
	}
	return s.store.CreateFile(ctx, f)
}

func (s *Server) transcodeAudioAsync(entryID string, audio store.File) {
	if !media.FFmpegAvailable() {
		return
	}
	// 已经是 AAC/MP3 这类通用格式就不用转
	codec := strings.ToLower(derefStr(audio.Codec))
	if codec == "aac" || codec == "mp3" || codec == "opus" || codec == "vorbis" {
		return
	}
	// 已经有转码版本就不重复
	if e, err := s.store.GetEntry(context.Background(), entryID); err == nil {
		for _, rel := range e.Relations {
			if rel.Role == "audio" && rel.Source == "transcoded" {
				return
			}
		}
	}

	ctx := context.Background()
	src, err := s.absMediaPath(audio.StoragePath)
	if err != nil {
		s.log.Warn("音频转码：源路径异常", "entry", entryID, "err", err)
		return
	}
	tmp, err := os.CreateTemp(s.uploadTmp, "webaudio-*.m4a")
	if err != nil {
		s.log.Warn("音频转码：创建临时文件失败", "err", err)
		return
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	if err := media.TranscodeAudio(ctx, src, tmpPath, "320k"); err != nil {
		s.log.Warn("音频转码失败", "entry", entryID, "err", err)
		return
	}
	file, err := s.registerGeneratedPathCtx(ctx, s.generatedOwner(entryID), "audio.m4a", tmpPath, "audio/mp4", "audio")
	if err != nil {
		s.log.Warn("音频转码：入库失败", "entry", entryID, "err", err)
		return
	}
	if err := s.store.AddRelation(ctx, entryID, store.NewRelation{
		FileID: file.ID, Role: "audio", Quality: "hq", Source: "transcoded",
	}); err != nil && !errors.Is(err, store.ErrConflict) {
		s.log.Warn("音频转码：写入关联失败", "entry", entryID, "err", err)
		return
	}
	s.log.Info("音频转码完成", "entry", entryID, "size", file.SizeBytes)
}

// insertGeneratedFileCtx 是 insertGeneratedFile 的 context 版本（供后台任务使用）。
func (s *Server) insertGeneratedFileCtx(ctx context.Context, ownerID, name, mimeType, kind, rel string, size int64, sha string) (store.File, error) {
	owner := ownerID
	f := store.File{
		ID: uuid.NewString(), SHA256: sha, SizeBytes: size, MimeType: mimeType,
		Kind: kind, StoragePath: rel, OriginalName: &name, UploadedBy: &owner,
	}
	if f.Kind == "image" || f.Kind == "audio" {
		if probe, err := media.ProbeFile(ctx, filepath.Join(s.cfg.MediaRoot, rel)); err == nil {
			f.DurationMS, f.BitrateKbps, f.Codec = probe.DurationMS, probe.BitrateKbps, probe.Codec
			f.SampleRate, f.BitsPerSample, f.Channels = probe.SampleRate, probe.BitsPerSample, probe.Channels
			f.Width, f.Height = probe.Width, probe.Height
		}
	}
	return s.store.CreateFile(ctx, f)
}

// registerGeneratedBytesCtx 与 registerGeneratedBytes 相同，但接受 context（后台任务用）。
func (s *Server) registerGeneratedBytesCtx(ctx context.Context, ownerID, name string, data []byte, mimeType string) (store.File, error) {
	if int64(len(data)) > maxEntryFileBytes {
		return store.File{}, fmt.Errorf("生成文件过大")
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	if existing, err := s.store.GetFileBySHA(ctx, sha); err == nil {
		return existing, nil
	}
	ext := strings.ToLower(filepath.Ext(name))
	rel := media.ContentPath(sha, ext)
	dest := filepath.Join(s.cfg.MediaRoot, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return store.File{}, err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return store.File{}, err
	}
	return s.insertGeneratedFileCtx(ctx, ownerID, name, mimeType, media.KindFor(name, mimeType), rel, int64(len(data)), sha)
}

// videoCoverRelations 用视频首帧生成 1:1 封面（大图 + 小图），都按 sha256 去重入库。
func (s *Server) videoCoverRelations(ctx context.Context, ownerID string, video store.File) ([]store.NewRelation, error) {
	if !media.FFmpegAvailable() {
		return nil, media.ErrFFmpegUnavailable
	}
	src, err := s.absMediaPath(video.StoragePath)
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(s.uploadTmp, "coverframe-*.jpg")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	if err := media.GenerateCoverFromVideo(ctx, src, tmpPath, media.CoverLargeSize); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, err
	}
	img, _, err := media.DecodeImage(raw)
	if err != nil {
		return nil, err
	}
	large, err := media.RenderCover(img, media.CoverLargeSize)
	if err != nil {
		return nil, err
	}
	medium, err := media.RenderCover(img, media.CoverMediumSize)
	if err != nil {
		return nil, err
	}
	small, err := media.RenderCover(img, media.CoverSmallSize)
	if err != nil {
		return nil, err
	}

	largeFile, err := s.registerGeneratedBytesCtx(ctx, ownerID, "cover_large"+large.Ext, large.Data, large.MIME)
	if err != nil {
		return nil, err
	}
	mediumFile, err := s.registerGeneratedBytesCtx(ctx, ownerID, "cover_medium"+medium.Ext, medium.Data, medium.MIME)
	if err != nil {
		return nil, err
	}
	smallFile, err := s.registerGeneratedBytesCtx(ctx, ownerID, "cover_small"+small.Ext, small.Data, small.MIME)
	if err != nil {
		return nil, err
	}
	// source 用 extracted：表示由源视频派生出来的（CHECK 约束里已有的取值）
	return []store.NewRelation{
		{FileID: largeFile.ID, Role: "cover_large", Source: "extracted"},
		{FileID: mediumFile.ID, Role: "cover_medium", Source: "extracted"},
		{FileID: smallFile.ID, Role: "cover_small", Source: "extracted"},
	}, nil
}

// replaceCover 把条目的封面替换为指定图片文件（空字符串表示移除）。
// 会重新渲染大图/小图两份，并按 sha256 去重入库——封面和其它资源一样都走 files 表。
func (s *Server) replaceCover(r *http.Request, entryID, ownerID, imageFileID string) error {
	for _, role := range []string{"cover_large", "cover_medium", "cover_small"} {
		if err := s.store.DeleteEntryRelationsByRole(r.Context(), entryID, role); err != nil {
			return err
		}
	}
	if imageFileID == "" {
		return nil
	}

	img, err := s.store.GetFile(r.Context(), imageFileID)
	if err != nil {
		return fmt.Errorf("封面文件不存在")
	}
	if img.Kind != "image" {
		return fmt.Errorf("只能使用图片作为封面")
	}
	abs, err := s.absMediaPath(img.StoragePath)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	decoded, _, err := media.DecodeImage(raw)
	if err != nil {
		return fmt.Errorf("封面解码失败")
	}
	large, err := media.RenderCover(decoded, media.CoverLargeSize)
	if err != nil {
		return err
	}
	medium, err := media.RenderCover(decoded, media.CoverMediumSize)
	if err != nil {
		return err
	}
	small, err := media.RenderCover(decoded, media.CoverSmallSize)
	if err != nil {
		return err
	}
	largeFile, err := s.registerGeneratedBytes(r, ownerID, "cover_large"+large.Ext, large.Data, large.MIME)
	if err != nil {
		return err
	}
	mediumFile, err := s.registerGeneratedBytes(r, ownerID, "cover_medium"+medium.Ext, medium.Data, medium.MIME)
	if err != nil {
		return err
	}
	smallFile, err := s.registerGeneratedBytes(r, ownerID, "cover_small"+small.Ext, small.Data, small.MIME)
	if err != nil {
		return err
	}
	for _, rel := range []store.NewRelation{
		{FileID: largeFile.ID, Role: "cover_large", Source: "upload"},
		{FileID: mediumFile.ID, Role: "cover_medium", Source: "upload"},
		{FileID: smallFile.ID, Role: "cover_small", Source: "upload"},
	} {
		if err := s.store.AddRelation(r.Context(), entryID, rel); err != nil {
			return err
		}
	}
	return nil
}

// adoptCoverFromEntry 把「某个用户可见的条目」的封面设为当前条目的封面。
// 权限标准就是「看得见」：能访问到对方条目（自己 / 管理员 / shared / global）即可取用。
// 不复制图片文件，直接复用同一份 files 记录，引用计数 +1，所以不会额外占用空间。
func (s *Server) adoptCoverFromEntry(r *http.Request, targetID, sourceID string, user *store.User) error {
	source, err := s.store.GetEntry(r.Context(), sourceID)
	if err != nil {
		return fmt.Errorf("来源作品不存在")
	}
	if err := s.canSeeEntry(user, source); err != nil {
		return fmt.Errorf("看不到该作品的封面")
	}

	var large, medium, small *store.Relation
	for i := range source.Relations {
		switch source.Relations[i].Role {
		case "cover_large":
			large = &source.Relations[i]
		case "cover_medium":
			medium = &source.Relations[i]
		case "cover_small":
			small = &source.Relations[i]
		}
	}
	if large == nil {
		return fmt.Errorf("来源作品没有封面")
	}

	for _, role := range []string{"cover_large", "cover_medium", "cover_small"} {
		if err := s.store.DeleteEntryRelationsByRole(r.Context(), targetID, role); err != nil {
			return err
		}
	}
	if err := s.store.AddRelation(r.Context(), targetID, store.NewRelation{
		FileID: large.File.ID, Role: "cover_large", Source: "replaced",
	}); err != nil {
		return err
	}
	if medium != nil {
		if err := s.store.AddRelation(r.Context(), targetID, store.NewRelation{
			FileID: medium.File.ID, Role: "cover_medium", Source: "replaced",
		}); err != nil {
			return err
		}
	}
	if small != nil {
		if err := s.store.AddRelation(r.Context(), targetID, store.NewRelation{
			FileID: small.File.ID, Role: "cover_small", Source: "replaced",
		}); err != nil {
			return err
		}
	}
	return nil
}

// regenerateVideoCover 用条目对应视频的首帧重新生成封面（手动触发 / 批量补齐共用）。
func (s *Server) regenerateVideoCover(ctx context.Context, entryID, ownerID string) error {
	entry, err := s.store.GetEntry(ctx, entryID)
	if err != nil {
		return err
	}
	var video *store.File
	for i := range entry.Relations {
		if entry.Relations[i].Role == "video" {
			video = &entry.Relations[i].File
			break
		}
	}
	if video == nil {
		return fmt.Errorf("该条目没有视频，无法生成首帧封面")
	}
	rels, err := s.videoCoverRelations(ctx, ownerID, *video)
	if err != nil {
		return err
	}
	if err := s.store.DeleteEntryRelationsByRole(ctx, entryID, "cover_large"); err != nil {
		return err
	}
	if err := s.store.DeleteEntryRelationsByRole(ctx, entryID, "cover_small"); err != nil {
		return err
	}
	for _, rel := range rels {
		if err := s.store.AddRelation(ctx, entryID, rel); err != nil {
			return err
		}
	}
	return nil
}

// handleRegenerateCover 手动触发：用视频首帧重新生成封面。
func (s *Server) handleRegenerateCover(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	entry, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if entry.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能修改自己的条目")
		return
	}
	if err := s.regenerateVideoCover(r.Context(), entry.ID, entry.OwnerID); err != nil {
		writeProblem(w, http.StatusUnprocessableEntity, "生成封面失败", err.Error())
		return
	}
	updated, err := s.store.GetEntry(r.Context(), entry.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.cover_regenerate", "media_entry", entry.ID, nil,
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// videoQualityLabel 把视频高度映射成前端展示用的画质标记。
func videoQualityLabel(height int64) any {
	switch {
	case height >= 2160:
		return "2160p"
	case height >= 1440:
		return "1440p"
	case height >= 1080:
		return "1080p"
	case height >= 720:
		return "720p"
	case height >= 480:
		return "480p"
	case height > 0:
		return fmt.Sprintf("%dp", height)
	default:
		return nil
	}
}

// videoFilePlayable 判断一个文件能否被浏览器直接播放（H.264 + MP4 容器）。
func videoFilePlayable(f store.File) bool {
	if !strings.EqualFold(derefStr(f.Codec), "h264") {
		return false
	}
	return strings.Contains(strings.ToLower(f.MimeType), "mp4")
}

// normalizeServeMIME 统一修正历史/不同系统探测出来的 MIME，
// 避免 Chrome 因为 audio/x-flac 这类写法拒绝播放。
func normalizeServeMIME(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "audio/x-flac", "audio/flac", "application/x-flac":
		return "audio/flac"
	case "audio/x-m4a", "audio/m4a", "audio/mp4a-latm":
		return "audio/mp4"
	case "audio/x-ogg", "audio/opus", "application/ogg":
		return "audio/ogg"
	case "audio/x-wav", "audio/wave", "audio/vnd.wave":
		return "audio/wav"
	case "audio/x-mp3", "audio/mp3", "audio/mpeg3":
		return "audio/mpeg"
	default:
		return mimeType
	}
}

// handleReplaceSource 换源：把条目当前的源文件换成刚上传的文件（owner 或管理员）。
// 只替换源文件索引（source='replaced'，标记为原声）；旧的转码产物保留；
// **不排队任何转码任务**，与全局「自动转码」开关无关。
func (s *Server) handleReplaceSource(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	entry, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if entry.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能替换自己条目的源文件")
		return
	}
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
	role := "audio"
	wantKind := "audio"
	if entry.Kind == "mv" {
		role = "video"
		wantKind = "video"
	}
	if file.Kind != wantKind {
		writeProblem(w, http.StatusUnprocessableEntity, "文件类型不符",
			map[bool]string{true: "MV 只能用视频文件替换源", false: "歌曲只能用音频文件替换源"}[entry.Kind == "mv"])
		return
	}

	var quality *string
	original := false
	if role == "audio" {
		// 换源上传的文件只标记为「原声」：档位仍按码率推断，但原声标记恒为真
		tier, _ := inferTierOf(file)
		quality = &tier
		original = true
	}
	if err := s.store.ReplaceSourceRelation(r.Context(), entry.ID, role, file.ID, quality, original); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeProblem(w, http.StatusUnprocessableEntity, "无法替换", "该条目没有可替换的源文件关联")
		case errors.Is(err, store.ErrConflict):
			writeProblem(w, http.StatusUnprocessableEntity, "无需替换", "新上传的文件与当前源文件相同")
		default:
			writeProblem(w, http.StatusInternalServerError, "替换失败", err.Error())
		}
		return
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.replace_source", "media_entry", entry.ID,
		map[string]any{"file_id": file.ID, "role": role}, clientIP(r), r.UserAgent())
	// 换源后按新源文件重新计算响度增益（与转码无关，后台执行）
	s.scheduleGainForSource(entry.ID, file.ID)
	updated, err := s.store.GetEntry(r.Context(), entry.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.entryView(updated))
}

// handleRegenerateTranscode 手动触发单个条目重新转码（owner 或管理员）。
// 视频：重转三档清晰度；音频：重转 AAC 两档 + Ogg 无损档。原始文件不动。
func (s *Server) handleRegenerateTranscode(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	entry, err := s.store.GetEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "条目不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if entry.OwnerID != user.ID && user.Role != "admin" {
		writeProblem(w, http.StatusForbidden, "无权限", "只能重新转码自己的条目")
		return
	}

	var video, audio *store.File
	for i := range entry.Relations {
		rel := &entry.Relations[i]
		switch rel.Role {
		case "video":
			video = &rel.File
		case "audio":
			// 原始音频（上传 / 抽出的音轨）；转码产物不算
			if rel.Source != "transcoded" && audio == nil {
				audio = &rel.File
			}
		}
	}

	queued := 0
	if video != nil {
		s.enqueueTranscodeForce(r.Context(), entry.ID, video.ID, true,
			"video_web", "video_web_720", "video_web_low")
		queued += 3
	}
	if audio != nil {
		// 手动重转：先删掉现有转码产物，按新规则重新判定源档位，再按阶梯转码
		sourceRel := findSourceAudioRelation(entry)
		tier, original := inferTierOf(*audio)
		if sourceRel != nil {
			if _, err := s.store.DeleteTranscodedAudioRelations(r.Context(), entry.ID); err != nil {
				s.log.Warn("清理旧转码音频失败", "entry", entry.ID, "err", err)
			}
			if err := s.store.UpdateRelationQuality(r.Context(), sourceRel.ID, tier, original); err != nil {
				s.log.Warn("更新源音频档位失败", "entry", entry.ID, "err", err)
			}
		}
		queued += s.enqueueAudioLadder(r.Context(), entry.ID, audio.ID, tier, true, isFlacSource(*audio))
	}
	if queued == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "无法转码", "该条目没有可转码的音视频关联")
		return
	}

	s.store.InsertAudit(r.Context(), user.ID, "media.retranscode", "media_entry", entry.ID,
		map[string]any{"queued": queued}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued})
}

// guestAccessEnabled 读取「是否允许游客访问」设置（默认允许）。
func (s *Server) guestAccessEnabled(ctx context.Context) bool {
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return true
	}
	if v, ok := settings["guest_access_enabled"].(bool); ok {
		return v
	}
	// 兼容存成数字/字符串的情况
	if v, ok := settings["guest_access_enabled"].(float64); ok {
		return v != 0
	}
	return true
}

// checkEntryVisible 判断某次访问能否读到该条目：
//   - 管理员 / 所有者：总是可以
//   - 已登录：shared、global 可见
//   - 游客：仅 global，且站点需开启游客访问
func (s *Server) checkEntryVisible(ctx context.Context, user *store.User, entry store.Entry) error {
	if user != nil {
		if user.Role == "admin" || entry.OwnerID == user.ID {
			return nil
		}
		if entry.Visibility == "shared" || entry.Visibility == "global" {
			return nil
		}
		return errors.New("该条目不可见")
	}
	if !s.guestAccessEnabled(ctx) {
		return errors.New("站点未开启游客访问")
	}
	if entry.Visibility == "global" {
		return nil
	}
	return errors.New("该内容需要登录后查看")
}

// handleBatchDeleteEntries 批量删除条目（每个条目单独校验归属：所有者或管理员）。
// 返回成功数量与逐个失败原因，方便前端提示哪些被跳过。
func (s *Server) handleBatchDeleteEntries(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if len(body.IDs) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "ids 不能为空")
		return
	}
	if len(body.IDs) > 200 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多删除 200 条")
		return
	}

	deleted := 0
	type skippedItem struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	skipped := make([]skippedItem, 0)

	for _, id := range body.IDs {
		entry, err := s.store.GetEntry(r.Context(), id)
		if err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "条目不存在"})
			continue
		}
		if entry.OwnerID != user.ID && user.Role != "admin" {
			skipped = append(skipped, skippedItem{ID: id, Reason: "无权限"})
			continue
		}
		if err := s.store.DeleteEntry(r.Context(), id); err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "删除失败"})
			continue
		}
		deleted++
		s.store.InsertAudit(r.Context(), user.ID, "media.delete", "media_entry", id,
			map[string]any{"title": entry.Title, "batch": true}, clientIP(r), r.UserAgent())
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": deleted, "skipped": skipped, "total": len(body.IDs),
	})
}

// hasCoverRole 判断条目是否已有某个封面档位。
func hasCoverRole(e store.Entry, role string) bool {
	for i := range e.Relations {
		if e.Relations[i].Role == role {
			return true
		}
	}
	return false
}

// ensureCoverMedium 为老条目按需补出 128×128 封面：
// 从大图重新渲染一份、按 sha256 去重入库并挂上关系，失败时返回 nil（调用方回退到大图）。
func (s *Server) ensureCoverMedium(r *http.Request, e store.Entry) (*store.Relation, error) {
	var large *store.File
	for i := range e.Relations {
		if e.Relations[i].Role == "cover_large" {
			large = &e.Relations[i].File
			break
		}
	}
	if large == nil {
		return nil, nil
	}
	absPath, err := s.absMediaPath(large.StoragePath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	img, _, err := media.DecodeImage(raw)
	if err != nil {
		return nil, err
	}
	medium, err := media.RenderCover(img, media.CoverMediumSize)
	if err != nil {
		return nil, err
	}
	file, err := s.registerGeneratedBytesCtx(r.Context(), e.OwnerID, "cover_medium"+medium.Ext, medium.Data, medium.MIME)
	if err != nil {
		return nil, err
	}
	if err := s.store.AddRelation(r.Context(), e.ID, store.NewRelation{
		FileID: file.ID, Role: "cover_medium", Source: "replaced",
	}); err != nil {
		return nil, err
	}
	rel := store.Relation{File: file, Role: "cover_medium"}
	return &rel, nil
}

// handleBatchUpdateEntries 批量设置可见性与是否允许下载（owner 或管理员）。
func (s *Server) handleBatchUpdateEntries(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		IDs          []string `json:"ids"`
		Visibility   *string  `json:"visibility"`
		Downloadable *bool    `json:"downloadable"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	if len(body.IDs) == 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "ids 不能为空")
		return
	}
	if len(body.IDs) > 200 {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "一次最多修改 200 条")
		return
	}
	if body.Visibility == nil && body.Downloadable == nil {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 与 downloadable 至少提供一个")
		return
	}
	if body.Visibility != nil && *body.Visibility != "private" && *body.Visibility != "shared" && *body.Visibility != "global" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "visibility 取值不合法")
		return
	}

	type skippedItem struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	updated := 0
	skipped := make([]skippedItem, 0)

	patch := store.EntryPatch{Visibility: body.Visibility, Downloadable: body.Downloadable}
	for _, id := range body.IDs {
		entry, err := s.store.GetEntry(r.Context(), id)
		if err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "条目不存在"})
			continue
		}
		if entry.OwnerID != user.ID && user.Role != "admin" {
			skipped = append(skipped, skippedItem{ID: id, Reason: "无权限"})
			continue
		}
		// admin_note 等其它字段不在此接口的修改范围内
		if _, err := s.store.UpdateEntry(r.Context(), id, patch); err != nil {
			skipped = append(skipped, skippedItem{ID: id, Reason: "更新失败"})
			continue
		}
		updated++
	}
	s.store.InsertAudit(r.Context(), user.ID, "media.batch_update", "media_entry", "",
		map[string]any{"ids": len(body.IDs), "updated": updated, "visibility": body.Visibility, "downloadable": body.Downloadable},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{
		"updated": updated, "skipped": skipped, "total": len(body.IDs),
	})
}

// autoTranscodeEnabled 读取「自动转码」设置（缺省开启）。
func (s *Server) autoTranscodeEnabled(r *http.Request) bool {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		return true
	}
	if v, ok := settings["auto_transcode"].(bool); ok {
		return v
	}
	return true
}

// tierRankOf 返回音频关联的档位排名（hires=0；越小越高）。
func tierRankOf(rel *store.Relation) int {
	rank := len(audioTierQualities)
	if rel == nil || rel.Quality == nil {
		return rank
	}
	for i, q := range audioTierQualities {
		if q == *rel.Quality {
			return i
		}
	}
	return rank
}

// findSourceAudioRelation 找出条目的原始音频关联（上传或从视频抽出的音轨）。
func findSourceAudioRelation(e store.Entry) *store.Relation {
	for i := range e.Relations {
		rel := &e.Relations[i]
		if rel.Role == "audio" && rel.Source != "transcoded" {
			return rel
		}
	}
	return nil
}

// pickAudioRelation 选一条音频关联：先精确匹配请求档位（同档优先转码产物），
// 否则回退到可用的最高档；「原声」不参与默认选路，只有在没有其它可用时才用它。
func pickAudioRelation(e store.Entry, wantQuality string, restricted bool) *store.Relation {
	// 原声：永远是上传/抽出的源文件
	if wantQuality == "original" {
		for i := range e.Relations {
			rel := &e.Relations[i]
			if rel.Role == "audio" && rel.Source != "transcoded" {
				return rel
			}
		}
		return nil
	}
	var exact, exactSource *store.Relation
	bestRank := len(audioTierQualities)
	var best *store.Relation
	for i := range e.Relations {
		rel := &e.Relations[i]
		if rel.Role != "audio" {
			continue
		}
		if restricted && !entryAllowsQuality(e, "audio", relationQualityKey(rel)) {
			continue
		}
		if rel.Quality != nil && *rel.Quality == wantQuality {
			// 同档位既有转码产物又有源文件时优先给转码产物（源文件走 quality=original）
			if rel.Source == "transcoded" {
				if exact == nil {
					exact = rel
				}
			} else if exactSource == nil {
				exactSource = rel
			}
			continue
		}
		// 回退候选：只看档位，原声不参与默认选路
		if rank := tierRankOf(rel); rank < bestRank {
			bestRank = rank
			best = rel
		}
	}
	if exact != nil {
		return exact
	}
	if exactSource != nil {
		return exactSource
	}
	return best
}
