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

	"github.com/google/uuid"
	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// maxEntryFileBytes 生成文件的兜底大小上限（封面、抽出的音轨）。
const maxEntryFileBytes = 2 << 30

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

// generatedOwner 取条目所有者，用于生成文件归属。
func (s *Server) generatedOwner(entryID string) string {
	if e, err := s.store.GetEntry(context.Background(), entryID); err == nil {
		return e.OwnerID
	}
	return ""
}

// registerGeneratedPathCtx 统一登记抽取音轨与转码产物。
func (s *Server) registerGeneratedPathCtx(ctx context.Context, ownerID, name, srcPath, mimeType, kind string) (store.File, error) {
	sha, size, err := media.HashFile(srcPath)
	if err != nil {
		return store.File{}, err
	}
	if existing, err := s.store.GetFileBySHA(ctx, sha); err == nil {
		// 重建清单时哈希通常不变。文件丢失时也要修复物理文件，不能只复用数据库行。
		dest, err := s.absMediaPath(existing.StoragePath)
		if err != nil {
			return store.File{}, err
		}
		if _, err := os.Stat(dest); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				return store.File{}, err
			}
			if err := os.Rename(srcPath, dest); err != nil {
				return store.File{}, err
			}
		} else if err != nil {
			return store.File{}, err
		}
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
	return s.insertGeneratedFileCtx(ctx, ownerID, name, mimeType, kind, rel, size, sha)
}

func (s *Server) insertGeneratedFileCtx(ctx context.Context, ownerID, name, mimeType, kind, rel string, size int64, sha string) (store.File, error) {
	owner := ownerID
	f := store.File{
		ID: uuid.NewString(), SHA256: sha, SizeBytes: size, MimeType: mimeType,
		Kind: kind, StoragePath: rel, OriginalName: &name, UploadedBy: &owner,
	}
	// HLS 清单不交给 ffprobe，避免误解析相对 URI；片段的元数据继承自播放副本。
	if kind != "other" {
		if probe, err := media.ProbeFile(ctx, filepath.Join(s.cfg.MediaRoot, rel)); err == nil {
			f.DurationMS, f.BitrateKbps, f.Codec = probe.DurationMS, probe.BitrateKbps, probe.Codec
			f.SampleRate, f.BitsPerSample, f.Channels = probe.SampleRate, probe.BitsPerSample, probe.Channels
			f.Width, f.Height = probe.Width, probe.Height
		}
	}
	file, err := s.store.CreateFile(ctx, f)
	if errors.Is(err, store.ErrConflict) {
		return s.store.GetFileBySHA(ctx, sha)
	}
	return file, err
}

// registerGeneratedBytesCtx 按内容去重并登记封面文件。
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
