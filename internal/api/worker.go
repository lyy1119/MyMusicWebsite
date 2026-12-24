package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// transcodePayload 是转码任务的参数，存在 media_jobs.payload_json。
type transcodePayload struct {
	EntryID string `json:"entry_id"`
	FileID  string `json:"file_id"`
	// Variant: audio_hq | audio_fluent | video_web | video_web_720 | video_web_low | cover
	Variant string `json:"variant"`
	// Force 为真时忽略「已存在同角色产物」，重新编码并替换旧产物
	Force bool `json:"force"`
}

// 转码变体的目标参数，对齐 Readme 1.3 的音质/清晰度阶梯。
type transcodeTarget struct {
	kind    string // audio | video
	role    string
	quality string
	bitrate string
	// flacBits > 0 表示输出 FLAC（无损/Hi-Res 档）：16 → 16bit/44.1k，
	// 24 → 24bit/48k（Hi-Res 档）。压缩码率随内容变化。
	flacBits int
	flacRate int
	crf      int
	maxH     int
	maxKbps  int
	fileName string
	mime     string
}

var transcodeTargets = map[string]transcodeTarget{
	// 音质阶梯：流畅 98k / 标准 192k / 高品质 320k（都是 AAC），无损与 Hi-Res 用 FLAC
	"audio_fluent":   {kind: "audio", role: "audio", quality: "fluent", bitrate: "98k", fileName: "audio_fluent.m4a", mime: "audio/mp4"},
	"audio_standard": {kind: "audio", role: "audio", quality: "standard", bitrate: "192k", fileName: "audio_standard.m4a", mime: "audio/mp4"},
	"audio_hq":       {kind: "audio", role: "audio", quality: "hq", bitrate: "320k", fileName: "audio_hq.m4a", mime: "audio/mp4"},
	"audio_lossless": {kind: "audio", role: "audio", quality: "lossless", flacBits: 16, flacRate: 44100,
		fileName: "audio_lossless.flac", mime: "audio/flac"},
	"audio_hires": {kind: "audio", role: "audio", quality: "hires", flacBits: 24, flacRate: 48000,
		fileName: "audio_hires.flac", mime: "audio/flac"},
	// 历史变体：无损音频的 Ogg 封装版（新阶梯不再生成，保留以兼容排队中的旧任务）
	"audio_ogg": {kind: "audio", role: "audio", quality: "lossless_ogg", fileName: "audio_lossless.oga", mime: "audio/ogg"},
	// 清晰度阶梯：capped-CRF，避免高动态画面把码率顶到几十 Mbps
	"video_web":     {kind: "video", role: "video_web", crf: 23, maxH: 1080, maxKbps: 2200, fileName: "video_web.mp4", mime: "video/mp4"},
	"video_web_720": {kind: "video", role: "video_web_720", crf: 23, maxH: 720, maxKbps: 1300, fileName: "video_web_720.mp4", mime: "video/mp4"},
	"video_web_low": {kind: "video", role: "video_web_low", crf: 23, maxH: 480, maxKbps: 700, fileName: "video_web_low.mp4", mime: "video/mp4"},
}

// StartTranscodeWorker 常驻消费转码任务，上传后就后台跑，播放端不需要等待提示。
func (s *Server) StartTranscodeWorker(ctx context.Context) {
	// 上次进程崩溃 / 被强制重启时正在跑的任务会永远停在 running：启动时重新排队
	if n, err := s.store.RequeueRunningJobs(ctx); err != nil {
		s.log.Warn("重新排队遗留的转码任务失败", "err", err)
	} else if n > 0 {
		s.log.Info("已把上次遗留的运行中任务重新排队", "count", n)
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.DrainTranscode(ctx)
		}
	}
}

// DrainTranscode 立即处理一轮转码任务（入队后调用，避免等轮询）。
//
// 串行：同一时间只允许一个 goroutine 在跑（包括后台周期 worker 与入队后的立即唤醒）。
// 拿到锁后循环领取任务，每个任务内部是一个 ffmpeg 进程，前一个结束后才领取下一个。
func (s *Server) DrainTranscode(ctx context.Context) {
	s.transcodeMu.Lock()
	defer s.transcodeMu.Unlock()
	for {
		job, err := s.store.ClaimJob(ctx, []string{"transcode"})
		if errors.Is(err, store.ErrNotFound) {
			return
		}
		if err != nil {
			s.log.Warn("领取转码任务失败", "err", err)
			return
		}
		s.processTranscodeJob(ctx, job)
	}
}

func (s *Server) processTranscodeJob(ctx context.Context, job store.Job) {
	raw, err := s.store.JobPayload(ctx, job.ID)
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		return
	}
	var payload transcodePayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", "任务参数解析失败")
		return
	}
	// 封面任务：取视频首帧生成 1:1 封面（批量补齐历史 MV 用）
	if payload.Variant == "cover" {
		if !media.FFmpegAvailable() {
			_ = s.store.FinishJob(ctx, job.ID, "canceled", "环境没有 ffmpeg")
			return
		}
		if err := s.regenerateVideoCover(ctx, payload.EntryID, s.generatedOwner(payload.EntryID)); err != nil {
			_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
			s.log.Warn("生成封面失败", "entry", payload.EntryID, "err", err)
			return
		}
		_ = s.store.FinishJob(ctx, job.ID, "succeeded", "")
		s.log.Info("已生成首帧封面", "entry", payload.EntryID)
		return
	}

	target, ok := transcodeTargets[payload.Variant]
	if !ok {
		_ = s.store.FinishJob(ctx, job.ID, "failed", "未知的转码变体: "+payload.Variant)
		return
	}
	if !media.FFmpegAvailable() {
		_ = s.store.FinishJob(ctx, job.ID, "canceled", "环境没有 ffmpeg")
		return
	}

	srcFile, err := s.store.GetFile(ctx, payload.FileID)
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", "源文件不存在")
		return
	}
	srcPath, err := s.absMediaPath(srcFile.StoragePath)
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		return
	}
	// 已经存在同角色/同音质的关联就不用重复转；force 时跳过这个检查
	if !payload.Force {
		if entry, err := s.store.GetEntry(ctx, payload.EntryID); err == nil {
			for _, rel := range entry.Relations {
				// 同档源音频不代表已有播放副本，尤其是 FLAC 源的 Ogg 任务。
				if target.kind == "audio" && rel.Source != "transcoded" {
					continue
				}
				if rel.Role == target.role && (target.quality == "" || derefStr(rel.Quality) == target.quality) {
					_ = s.store.FinishJob(ctx, job.ID, "succeeded", "已存在同类版本")
					return
				}
			}
		}
	}

	// 源文件本身已满足这一档（浏览器可直接播放、分辨率不高于目标、码率也低于上限）时不必重编码：
	// 播放端在没有该档产物时会回退到原始文件，画质更好且省一次有损转码。
	// 注意：高码率的 1080p 源不满足这些条件（码率超上限），因此仍会被转成新码率。
	if !payload.Force {
		if skip, reason := canUseSourceAsVariant(srcFile, target); skip {
			_ = s.store.FinishJob(ctx, job.ID, "succeeded", reason)
			s.log.Info("源文件已满足该档位，跳过转码", "entry", payload.EntryID,
				"variant", payload.Variant, "reason", reason)
			return
		}
	}

	// FLAC 源：转码产物一律用 Ogg 容器（有损档 → Ogg Vorbis，无损/Hi-Res 档 → Ogg FLAC）
	useOgg := target.kind == "audio" && isFlacSource(srcFile)
	fileName, mimeType := target.fileName, target.mime
	if useOgg && target.quality != "lossless_ogg" {
		if target.flacBits > 0 {
			fileName = strings.TrimSuffix(target.fileName, ".flac") + ".oga"
		} else {
			fileName = strings.TrimSuffix(target.fileName, ".m4a") + ".ogg"
		}
		mimeType = "audio/ogg"
	}
	tmp, err := os.CreateTemp(s.uploadTmp, "tc-*"+extOf(fileName))
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		return
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	start := time.Now()
	switch {
	case target.kind == "audio" && target.quality == "lossless_ogg":
		err = media.TranscodeAudioToOgg(ctx, srcPath, tmpPath)
	case target.kind == "audio" && target.flacBits > 0 && useOgg:
		err = media.TranscodeAudioToFlacOgg(ctx, srcPath, tmpPath, target.flacBits, target.flacRate)
	case target.kind == "audio" && target.flacBits > 0:
		err = media.TranscodeAudioToFlac(ctx, srcPath, tmpPath, target.flacBits, target.flacRate)
	case target.kind == "audio" && useOgg:
		err = media.TranscodeAudioToOggVorbis(ctx, srcPath, tmpPath, target.bitrate)
	case target.kind == "audio":
		err = media.TranscodeAudio(ctx, srcPath, tmpPath, target.bitrate)
	default:
		err = media.TranscodeVideoWith(ctx, srcPath, tmpPath, media.VideoTranscodeOptions{
			CRF: target.crf, MaxHeight: target.maxH, MaxBitrate: target.maxKbps,
		})
	}
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		s.log.Warn("转码失败", "entry", payload.EntryID, "variant", payload.Variant, "err", err)
		return
	}

	file, err := s.registerGeneratedPathCtx(ctx, s.generatedOwner(payload.EntryID), fileName, tmpPath, mimeType, target.kind)
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		return
	}
	if payload.Force && target.quality == "" {
		// 视频档位：同角色可能只有一条（唯一索引），先摘掉旧的再挂新的
		if err := s.store.DeleteEntryRelationsByRole(ctx, payload.EntryID, target.role); err != nil {
			_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
			return
		}
	}
	relationNote := ""
	if err := s.store.AddRelation(ctx, payload.EntryID, store.NewRelation{
		FileID: file.ID, Role: target.role, Quality: target.quality, Source: "transcoded",
	}); err != nil {
		if !errors.Is(err, store.ErrConflict) {
			_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
			s.log.Warn("转码关联写入失败", "entry", payload.EntryID, "err", err)
			return
		}
		relationNote = "已存在同类版本（本次转码结果未写入关联）"
	}
	_ = s.store.FinishJob(ctx, job.ID, "succeeded", relationNote)
	s.log.Info("转码完成", "entry", payload.EntryID, "variant", payload.Variant,
		"size", file.SizeBytes, "dur_ms", time.Since(start).Milliseconds())
}

// enqueueTranscode 入队并立即唤醒 worker；force 为真时重新编码并替换旧产物。
func (s *Server) enqueueTranscode(ctx context.Context, entryID, fileID string, variants ...string) {
	s.enqueueTranscodeForce(ctx, entryID, fileID, false, variants...)
}

// enqueueTranscodeForce 是 enqueueTranscode 的带 force 版本。
func (s *Server) enqueueTranscodeForce(ctx context.Context, entryID, fileID string, force bool, variants ...string) {
	for _, v := range variants {
		quality := ""
		if t, ok := transcodeTargets[v]; ok && t.kind == "audio" && t.quality != "" && t.quality != "lossless_ogg" {
			quality = t.quality
		}
		if err := s.store.EnqueueJobWithQuality(ctx, "transcode", entryID, fileID, quality, transcodePayload{
			EntryID: entryID, FileID: fileID, Variant: v, Force: force,
		}); err != nil {
			s.log.Warn("转码任务入队失败", "entry", entryID, "variant", v, "err", err)
		}
	}
	if len(variants) > 0 && s.transcodeKick != nil {
		// 只保留一个「待唤醒」的协程：批量重转时不会一下子起上千个 goroutine
		if s.transcodeKickPending.CompareAndSwap(false, true) {
			go func() {
				defer s.transcodeKickPending.Store(false)
				s.transcodeKick(context.Background())
			}()
		}
	}
}

func extOf(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[i:]
		}
	}
	return ""
}

// canUseSourceAsVariant 判断源文件能否直接当作该档位的产物使用（省掉一次有损重编码）。
// 条件：浏览器可直接播放 + 分辨率不高于目标 + 码率不高于目标上限。
func canUseSourceAsVariant(src store.File, target transcodeTarget) (bool, string) {
	codec := strings.ToLower(derefStr(src.Codec))

	if target.kind == "video" {
		if codec != "h264" || !strings.Contains(strings.ToLower(src.MimeType), "mp4") {
			return false, ""
		}
		if src.Height == nil || src.Width == nil || *src.Height == 0 {
			return false, ""
		}
		if *src.Height > int64(target.maxH) {
			return false, ""
		}
		// 码率未知时保守地认为不满足（避免把超大文件当成低码率档）
		if target.maxKbps > 0 && (src.BitrateKbps == nil || *src.BitrateKbps <= 0 ||
			*src.BitrateKbps > int64(target.maxKbps)) {
			return false, ""
		}
		return true, "源视频已是 h264/mp4 且分辨率与码率均不超过该档"
	}

	// 音频：码率不高于目标即可直接用
	if codec != "aac" && codec != "mp3" && codec != "opus" && codec != "vorbis" {
		return false, ""
	}
	// 无损/Hi-Res 档一律重编码（源不可能是同规格产物）
	if target.flacBits > 0 {
		return false, ""
	}
	limit := 0
	switch target.bitrate {
	case "320k":
		limit = 320
	case "192k":
		limit = 192
	case "128k":
		limit = 128
	case "98k":
		limit = 98
	}
	if limit == 0 || src.BitrateKbps == nil || *src.BitrateKbps <= 0 || *src.BitrateKbps > int64(limit) {
		return false, ""
	}
	return true, "源音频已是通用编码且码率不高于该档"
}

// tierVariant 把音质档位映射到转码变体名。
var tierVariant = map[string]string{
	"fluent":   "audio_fluent",
	"standard": "audio_standard",
	"hq":       "audio_hq",
	"lossless": "audio_lossless",
	"hires":    "audio_hires",
}

// transcodeVariantsForSourceTier 返回某个源音质需要转码生成的变体（从高到低）。
// 规则见 media.TranscodeTiersForSourceWithFlac：除低档副本外，Hi-Res 源还生成同档副本。
// FLAC 源额外把自身档位转一份 OGG（无损/Hi-Res → Ogg FLAC；有损档 → Ogg Vorbis）。
func transcodeVariantsForSourceTier(sourceTier string, flacSource bool) []string {
	tiers := media.TranscodeTiersForSourceWithFlac(sourceTier, flacSource)
	out := make([]string, 0, len(tiers))
	for _, tier := range tiers {
		if v, ok := tierVariant[tier]; ok {
			out = append(out, v)
		}
	}
	return out
}

// enqueueAudioLadder 按源档位把需要转码的下级档位全部入队。
func (s *Server) enqueueAudioLadder(ctx context.Context, entryID, fileID, sourceTier string, force, flacSource bool) int {
	variants := transcodeVariantsForSourceTier(sourceTier, flacSource)
	if len(variants) == 0 {
		return 0
	}
	s.enqueueTranscodeForce(ctx, entryID, fileID, force, variants...)
	return len(variants)
}

// isFlacSource 判断源文件是否是 FLAC（转码产物要用 Ogg 容器）。
func isFlacSource(f store.File) bool {
	if strings.EqualFold(derefStr(f.Codec), "flac") {
		return true
	}
	if strings.Contains(strings.ToLower(f.MimeType), "flac") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(f.StoragePath), ".flac")
}
