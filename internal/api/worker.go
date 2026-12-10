package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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
var transcodeTargets = map[string]struct {
	kind     string // audio | video
	role     string
	quality  string
	bitrate  string
	crf      int
	maxH     int
	maxKbps  int
	fileName string
	mime     string
}{
	"audio_hq":     {kind: "audio", role: "audio", quality: "hq", bitrate: "320k", fileName: "audio_hq.m4a", mime: "audio/mp4"},
	"audio_fluent": {kind: "audio", role: "audio", quality: "fluent", bitrate: "128k", fileName: "audio_fluent.m4a", mime: "audio/mp4"},
	// 清晰度阶梯：capped-CRF，避免高动态画面把码率顶到几十 Mbps
	"video_web":     {kind: "video", role: "video_web", crf: 23, maxH: 1080, maxKbps: 2200, fileName: "video_web.mp4", mime: "video/mp4"},
	"video_web_720": {kind: "video", role: "video_web_720", crf: 23, maxH: 720, maxKbps: 1300, fileName: "video_web_720.mp4", mime: "video/mp4"},
	"video_web_low": {kind: "video", role: "video_web_low", crf: 23, maxH: 480, maxKbps: 700, fileName: "video_web_low.mp4", mime: "video/mp4"},
}

// StartTranscodeWorker 常驻消费转码任务，上传后就后台跑，播放端不需要等待提示。
func (s *Server) StartTranscodeWorker(ctx context.Context) {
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
func (s *Server) DrainTranscode(ctx context.Context) {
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
				if rel.Role == target.role && (target.quality == "" || derefStr(rel.Quality) == target.quality) {
					_ = s.store.FinishJob(ctx, job.ID, "succeeded", "已存在同类版本")
					return
				}
			}
		}
	}

	tmp, err := os.CreateTemp(s.uploadTmp, "tc-*"+extOf(target.fileName))
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		return
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	start := time.Now()
	if target.kind == "audio" {
		err = media.TranscodeAudio(ctx, srcPath, tmpPath, target.bitrate)
	} else {
		err = media.TranscodeVideoWith(ctx, srcPath, tmpPath, media.VideoTranscodeOptions{
			CRF: target.crf, MaxHeight: target.maxH, MaxBitrate: target.maxKbps,
		})
	}
	if err != nil {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		s.log.Warn("转码失败", "entry", payload.EntryID, "variant", payload.Variant, "err", err)
		return
	}

	file, err := s.registerGeneratedPathCtx(ctx, s.generatedOwner(payload.EntryID), target.fileName, tmpPath, target.mime, target.kind)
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
	if err := s.store.AddRelation(ctx, payload.EntryID, store.NewRelation{
		FileID: file.ID, Role: target.role, Quality: target.quality, Source: "transcoded",
	}); err != nil && !errors.Is(err, store.ErrConflict) {
		_ = s.store.FinishJob(ctx, job.ID, "failed", err.Error())
		s.log.Warn("转码关联写入失败", "entry", payload.EntryID, "err", err)
		return
	}
	_ = s.store.FinishJob(ctx, job.ID, "succeeded", "")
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
		if err := s.store.EnqueueJob(ctx, "transcode", entryID, fileID, transcodePayload{
			EntryID: entryID, FileID: fileID, Variant: v, Force: force,
		}); err != nil {
			s.log.Warn("转码任务入队失败", "entry", entryID, "variant", v, "err", err)
		}
	}
	if len(variants) > 0 && s.transcodeKick != nil {
		go s.transcodeKick(context.Background())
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
