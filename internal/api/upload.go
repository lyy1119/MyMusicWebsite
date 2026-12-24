package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
	"github.com/tus/tusd/v2/pkg/handler"
)

func (s *Server) handleSmallUpload(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	// 外层限流留 1 MB 余量给 multipart 边界与头部；真正的文件大小由 header.Size 严格限制在 32 MB。
	r.Body = http.MaxBytesReader(w, r.Body, singleShotMaxBytes+(1<<20))

	// 先明确拒绝非 multipart 请求：客户端若把 FormData 序列化成 JSON，
	// 以前会落到下面的 413，提示「太大了请分片」，非常误导。
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "multipart/form-data") {
		writeProblem(w, http.StatusBadRequest, "请求格式错误",
			"单次上传必须使用 multipart/form-data，字段名为 file；大文件请走 /api/media/uploads 分片上传")
		return
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeProblem(w, http.StatusRequestEntityTooLarge, "文件过大或格式错误",
			fmt.Sprintf("单次上传上限 %d MB，更大的文件请走分片上传", singleShotMaxBytes>>20))
		return
	}
	// 大于 8 MB 的部分会被 Go 落到临时文件，处理完必须清理。
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll() //nolint:errcheck
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "缺少文件", "请用 multipart/form-data 的 file 字段上传")
		return
	}
	defer file.Close()

	if header.Size > singleShotMaxBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "文件过大",
			fmt.Sprintf("单次上传上限 %d MB，更大的文件请走分片上传", singleShotMaxBytes>>20))
		return
	}
	if err := s.checkQuota(u, header.Size); err != nil {
		writeProblem(w, http.StatusRequestEntityTooLarge, "配额不足", err.Error())
		return
	}

	tmp, err := os.CreateTemp(s.uploadTmp, "direct-*")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "写入失败", err.Error())
		return
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }

	written, err := io.Copy(tmp, file)
	closeErr := tmp.Close()
	if err != nil || closeErr != nil {
		cleanup()
		writeProblem(w, http.StatusInternalServerError, "写入失败", fmt.Sprint(err, closeErr))
		return
	}

	name := header.Filename
	if name == "" {
		name = "upload.bin"
	}
	f, dedup, err := s.finalizeUpload(r.Context(), tmpPath, name, u.ID)
	if err != nil {
		cleanup()
		writeProblem(w, http.StatusInternalServerError, "保存失败", err.Error())
		return
	}

	s.store.InsertAudit(r.Context(), u.ID, "media.upload", "file", f.ID,
		map[string]any{"name": name, "size": written, "dedup": dedup}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusCreated, uploadedFile{File: f, Deduplicated: dedup})
}

// handleListFiles 返回当前用户上传过的物理文件。
func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	page, size := pagination(r, 20)
	items, total, err := s.store.ListFilesByOwner(r.Context(), u.ID, page, size)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": page, "page_size": size,
	})
}

// finalizeUpload 是两条上传通道共用的收尾逻辑：哈希 -> 去重 -> 探测 -> 落盘 -> 入库 -> 结算配额。
func (s *Server) finalizeUpload(ctx context.Context, src, originalName, ownerID string) (store.File, bool, error) {
	sha, size, err := media.HashFile(src)
	if err != nil {
		return store.File{}, false, fmt.Errorf("计算哈希失败: %w", err)
	}
	if existing, err := s.store.GetFileBySHA(ctx, sha); err == nil {
		_ = os.Remove(src)
		return existing, true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.File{}, false, err
	}

	mimeType := media.DetectMIME(originalName)
	kind := media.KindFor(originalName, mimeType)

	var probe media.Probe
	if p, err := media.ProbeFile(ctx, src); err != nil {
		if !errors.Is(err, media.ErrProbeUnavailable) {
			s.log.Warn("ffprobe 探测失败，按无元数据处理", "err", err)
		}
	} else {
		probe = p
	}

	rel := media.ContentPath(sha, strings.ToLower(filepath.Ext(originalName)))
	dest := filepath.Join(s.cfg.MediaRoot, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return store.File{}, false, err
	}
	if err := os.Rename(src, dest); err != nil {
		if err := copyFile(src, dest); err != nil {
			return store.File{}, false, fmt.Errorf("移动文件失败: %w", err)
		}
		_ = os.Remove(src)
	}

	uploader := ownerID
	f := store.File{
		ID: uuid.NewString(), SHA256: sha, SizeBytes: size, MimeType: mimeType, Kind: kind,
		StoragePath: rel, OriginalName: &originalName, UploadedBy: &uploader,
		DurationMS: probe.DurationMS, BitrateKbps: probe.BitrateKbps, Codec: probe.Codec,
		SampleRate: probe.SampleRate, BitsPerSample: probe.BitsPerSample,
		Channels: probe.Channels, Width: probe.Width, Height: probe.Height,
	}

	created, err := s.store.CreateFile(ctx, f)
	if errors.Is(err, store.ErrConflict) {
		// 并发写入同一内容：保留先入库的那条，丢弃本次落盘副本。
		_ = os.Remove(dest)
		if existing, e := s.store.GetFileBySHA(ctx, sha); e == nil {
			return existing, true, nil
		}
		return store.File{}, false, err
	}
	if err != nil {
		_ = os.Remove(dest)
		return store.File{}, false, err
	}

	if err := s.store.AddUploadUsage(ctx, ownerID, size); err != nil {
		s.log.Warn("结算上传配额失败", "user", ownerID, "err", err)
	}
	return created, false, nil
}

func (s *Server) checkQuota(u *store.User, size int64) error {
	if u == nil {
		return errors.New("未登录")
	}
	if u.Role == "audience" {
		return errors.New("听众角色不支持上传")
	}
	if u.UploadLimitBytes == -1 {
		return nil
	}
	if u.UploadUsedBytes+size > u.UploadLimitBytes {
		return fmt.Errorf("已用 %d 字节，配额 %d 字节，本次需要 %d 字节",
			u.UploadUsedBytes, u.UploadLimitBytes, size)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func userFromContext(ctx context.Context) *store.User {
	u, _ := ctx.Value(ctxUser).(*store.User)
	return u
}

// decodeMetadataName 从 tus 的 Upload-Metadata 中取文件名（值为 base64，兼容明文）。
func decodeMetadataName(md handler.MetaData) string {
	if md == nil {
		return ""
	}
	for _, key := range []string{"filename", "name"} {
		if v, ok := md[key]; ok && v != "" {
			if decoded, err := base64.StdEncoding.DecodeString(v); err == nil && len(decoded) > 0 {
				return string(decoded)
			}
			return v
		}
	}
	return ""
}
