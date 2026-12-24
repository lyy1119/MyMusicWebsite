package api

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// coverRelationsFromRaw 供上传、提取、首帧重建共用，先备齐三档再交给存储层。
func (s *Server) coverRelationsFromRaw(ctx context.Context, ownerID string, raw []byte, source string) ([]store.NewRelation, error) {
	img, _, err := media.DecodeImage(raw)
	if err != nil {
		return nil, fmt.Errorf("封面解码失败: %w", err)
	}
	rels := make([]store.NewRelation, 0, 3)
	for _, v := range []struct {
		role string
		size int
	}{
		{"cover_large", media.CoverLargeSize},
		{"cover_medium", media.CoverMediumSize},
		{"cover_small", media.CoverSmallSize},
	} {
		cover, err := media.RenderCover(img, v.size)
		if err != nil {
			return nil, err
		}
		file, err := s.registerGeneratedBytesCtx(ctx, ownerID, v.role+cover.Ext, cover.Data, cover.MIME)
		if err != nil {
			return nil, err
		}
		rels = append(rels, store.NewRelation{FileID: file.ID, Role: v.role, Source: source})
	}
	return rels, nil
}

// videoCoverRelations 用视频首帧生成 1:1 封面（大、中、小图），都按 sha256 去重入库。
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
	return s.coverRelationsFromRaw(ctx, ownerID, raw, "extracted")
}

// replaceCover 把条目的封面替换为指定图片文件（空字符串表示移除）。
func (s *Server) replaceCover(r *http.Request, entryID, ownerID, imageFileID string) error {
	if imageFileID == "" {
		return s.store.ReplaceCoverRelations(r.Context(), entryID, nil)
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
	rels, err := s.coverRelationsFromRaw(r.Context(), ownerID, raw, "upload")
	if err != nil {
		return err
	}
	return s.store.ReplaceCoverRelations(r.Context(), entryID, rels)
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

	if !hasCoverRole(source, "cover_large") {
		return fmt.Errorf("来源作品没有封面")
	}
	var rels []store.NewRelation
	for _, rel := range source.Relations {
		switch rel.Role {
		case "cover_large", "cover_medium", "cover_small":
			rels = append(rels, store.NewRelation{FileID: rel.File.ID, Role: rel.Role, Source: "replaced"})
		}
	}
	return s.store.ReplaceCoverRelations(r.Context(), targetID, rels)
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
	return s.store.ReplaceCoverRelations(ctx, entryID, rels)
}
