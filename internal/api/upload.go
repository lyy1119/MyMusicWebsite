package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tus/tusd/v2/pkg/filestore"
	"github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"

	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

const (
	// maxUploadBytes 单个上传的总上限。
	maxUploadBytes int64 = 4 << 30
	// uploadStateTTL 上传会话状态的保留时间。
	uploadStateTTL = 7 * 24 * time.Hour
)

// uploadState 记录一次大文件上传的归属与收尾结果，存于 Redis（key: upload:{id}）。
// tusVersion 是实现的 tus 协议版本号。
const tusVersion = "1.0.0"

type uploadState struct {
	UploadID      string `json:"upload_id"`
	OwnerID       string `json:"owner_id"`
	State         string `json:"state"` // uploading / completed / failed / expired
	FileID        string `json:"file_id,omitempty"`
	Deduplicated  bool   `json:"deduplicated"`
	ReceivedBytes int64  `json:"received_bytes"`
	OriginalName  string `json:"original_name,omitempty"`
	Error         string `json:"error,omitempty"`
	CreatedAt     int64  `json:"created_at"`
}

type uploadedFile struct {
	File         store.File `json:"file"`
	Deduplicated bool       `json:"deduplicated"`
}

// initUploads 初始化 tusd（内嵌 unrouted handler）与临时目录。
func (s *Server) initUploads() error {
	tmpDir := filepath.Join(s.cfg.MediaRoot, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("创建上传临时目录失败: %w", err)
	}
	s.uploadTmp = tmpDir

	fs := filestore.New(tmpDir)
	composer := handler.NewStoreComposer()
	fs.UseIn(composer)
	composer.UseLocker(memorylocker.New())

	h, err := handler.NewUnroutedHandler(handler.Config{
		StoreComposer:   composer,
		BasePath:        "/api/media/uploads",
		MaxSize:         maxUploadBytes,
		DisableDownload: true,
		// 反向代理（Caddy/Nginx）下必须相信 X-Forwarded-Proto / X-Forwarded-Host：
		// 否则生成的上传地址会固定成 http://，而页面是 https，
		// 浏览器会把后续分片请求当成混合内容直接拦掉（表现：response code: n/a，服务端收不到请求）
		RespectForwardedHeaders:   true,
		PreUploadCreateCallback:   s.tusPreCreate,
		PreFinishResponseCallback: s.tusPostFinish,
	})
	if err != nil {
		return fmt.Errorf("初始化 tus 处理器失败: %w", err)
	}
	s.tus = h
	return nil
}

// tusPreCreate 在创建上传会话前鉴权、校配额，并预生成上传 ID 以便绑定归属。
func (s *Server) tusPreCreate(hook handler.HookEvent) (handler.HTTPResponse, handler.FileInfoChanges, error) {
	u := userFromContext(hook.Context)
	if u == nil {
		return handler.HTTPResponse{}, handler.FileInfoChanges{},
			handler.NewError("ERR_UNAUTHORIZED", "未登录", http.StatusUnauthorized)
	}
	if u.Role == "audience" {
		return handler.HTTPResponse{}, handler.FileInfoChanges{},
			handler.NewError("ERR_FORBIDDEN", "听众角色不支持上传", http.StatusForbidden)
	}
	if hook.Upload.Size > 0 {
		if err := s.checkQuota(u, hook.Upload.Size); err != nil {
			return handler.HTTPResponse{}, handler.FileInfoChanges{},
				handler.NewError("ERR_QUOTA", err.Error(), http.StatusRequestEntityTooLarge)
		}
	}

	id := uuid.NewString()
	state := uploadState{
		UploadID: id, OwnerID: u.ID, State: "uploading",
		OriginalName: decodeMetadataName(hook.Upload.MetaData),
		CreatedAt:    time.Now().Unix(),
	}
	if err := s.saveUploadState(hook.Context, state); err != nil {
		return handler.HTTPResponse{}, handler.FileInfoChanges{},
			handler.NewError("ERR_INTERNAL", "上传会话保存失败", http.StatusInternalServerError)
	}
	return handler.HTTPResponse{}, handler.FileInfoChanges{ID: id}, nil
}

// tusPostFinish 在传输完成后做哈希、探测、去重、入库与配额结算。
// 注意：这里不向客户端抛错（传输本身已成功），失败原因写入状态供 /result 查询。
func (s *Server) tusPostFinish(hook handler.HookEvent) (handler.HTTPResponse, error) {
	ctx := hook.Context
	id := hook.Upload.ID

	state, _ := s.loadUploadState(ctx, id)
	owner := state.OwnerID
	if owner == "" {
		if u := userFromContext(ctx); u != nil {
			owner = u.ID
		}
	}

	src := filepath.Join(s.uploadTmp, id)
	if _, err := os.Stat(src); err != nil {
		s.markUploadFailed(ctx, id, "上传临时文件不存在")
		return handler.HTTPResponse{}, nil
	}

	name := state.OriginalName
	if name == "" {
		name = decodeMetadataName(hook.Upload.MetaData)
	}
	if name == "" {
		name = id
	}

	file, dedup, err := s.finalizeUpload(ctx, src, name, owner)
	// 收尾后清理 tusd 的元数据文件。
	_ = os.Remove(src + ".info")
	if err != nil {
		s.log.Error("上传收尾失败", "upload_id", id, "err", err)
		s.markUploadFailed(ctx, id, err.Error())
		return handler.HTTPResponse{}, nil
	}

	state.State = "completed"
	state.FileID = file.ID
	state.Deduplicated = dedup
	state.ReceivedBytes = file.SizeBytes
	if err := s.saveUploadState(ctx, state); err != nil {
		s.log.Warn("保存上传结果失败", "upload_id", id, "err", err)
	}
	s.log.Info("上传完成", "upload_id", id, "file_id", file.ID, "size", file.SizeBytes, "dedup", dedup)
	return handler.HTTPResponse{}, nil
}

func (s *Server) markUploadFailed(ctx context.Context, id, msg string) {
	state, err := s.loadUploadState(ctx, id)
	if err != nil {
		state = uploadState{UploadID: id, CreatedAt: time.Now().Unix()}
	}
	state.State = "failed"
	state.Error = msg
	_ = s.saveUploadState(ctx, state)
}

func (s *Server) saveUploadState(ctx context.Context, st uploadState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.kv.Set(ctx, "upload:"+st.UploadID, string(raw), uploadStateTTL)
}

func (s *Server) loadUploadState(ctx context.Context, id string) (uploadState, error) {
	raw, err := s.kv.Get(ctx, "upload:"+id)
	if err != nil {
		return uploadState{}, err
	}
	var st uploadState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return uploadState{}, err
	}
	return st, nil
}

// ---------------------------------------------------------------- tus 路由

func (s *Server) handleTusPost(w http.ResponseWriter, r *http.Request) {
	if s.tus == nil {
		writeProblem(w, http.StatusServiceUnavailable, "上传服务不可用", "tus 处理器未初始化")
		return
	}
	// 兜底改写 Location：即便代理头不规范，也保证返回的上传地址与客户端访问的
	// 协议/主机一致，避免 https 页面拿到 http:// 地址被浏览器按混合内容拦掉。
	s.tus.PostFile(&locationRewriter{ResponseWriter: w, base: absoluteBaseURL(r)}, r)
}

// locationRewriter 把响应里的 Location 改写成「客户端访问本站点用的协议 + 主机」。
// 典型场景：站点在 Caddy/Nginx 后面走 HTTPS，而后端只看到 http。
type locationRewriter struct {
	http.ResponseWriter
	base  string
	wrote bool
}

func (l *locationRewriter) rewrite() {
	loc := l.Header().Get("Location")
	if loc == "" || l.base == "" {
		return
	}
	parsed, err := url.Parse(loc)
	if err != nil {
		return
	}
	base, err := url.Parse(l.base)
	if err != nil {
		return
	}
	parsed.Scheme = base.Scheme
	parsed.Host = base.Host
	l.Header().Set("Location", parsed.String())
}

func (l *locationRewriter) WriteHeader(code int) {
	if l.wrote {
		return
	}
	l.wrote = true
	l.rewrite()
	l.ResponseWriter.WriteHeader(code)
}

func (l *locationRewriter) Write(p []byte) (int, error) {
	if !l.wrote {
		l.WriteHeader(http.StatusOK)
	}
	return l.ResponseWriter.Write(p)
}

// Unwrap 让 http.ResponseController 能拿到原始 writer。
func (l *locationRewriter) Unwrap() http.ResponseWriter { return l.ResponseWriter }

// handleTusHead 查询上传进度。
//
// 这里刻意不调用 tusd 的 HeadFile：tusd 的 HEAD 也要拿 upload 锁，
// 而上一次 PATCH 如果在弱网下还在等 body（最长 NetworkTimeout），锁不会释放，
// HEAD 就会被阻塞到超时——浏览器侧看到的是
// "failed to resume upload ... response code: n/a"（请求根本没拿到响应）。
// 改为直接读磁盘上的分片文件大小 + .info 里的总长度来回答，无锁、即时返回。
func (s *Server) handleTusHead(w http.ResponseWriter, r *http.Request) {
	if !s.tusOwned(w, r) {
		return
	}
	id := r.PathValue("id")
	state, err := s.loadUploadState(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "上传会话不存在", "可能已过期或已被取消")
		return
	}

	// 已完成的上传：偏移等于总长度，客户端会直接收尾
	if state.State == "completed" {
		total := strconv.FormatInt(state.ReceivedBytes, 10)
		w.Header().Set("Tus-Resumable", tusVersion)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Upload-Offset", total)
		w.Header().Set("Upload-Length", total)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// .info 里存着创建时声明的总长度
	total := int64(0)
	if raw, err := os.ReadFile(filepath.Join(s.uploadTmp, id+".info")); err == nil {
		var info struct {
			Size   int64 `json:"Size"`
			Offset int64 `json:"Offset"`
		}
		if json.Unmarshal(raw, &info) == nil {
			total = info.Size
		}
	}
	// filestore 把分片写在 <tmp>/<id>（无后缀），追加写入，文件大小就是已接收字节数
	offset := int64(0)
	if st, err := os.Stat(filepath.Join(s.uploadTmp, id)); err == nil {
		offset = st.Size()
	}
	if total == 0 && offset == 0 {
		// 磁盘上已经没有数据（可能被清理），交回 tusd 处理以得到规范响应
		s.tus.HeadFile(w, tusSubPath(r))
		return
	}

	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Upload-Offset", strconv.FormatInt(offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(total, 10))
	w.WriteHeader(http.StatusNoContent)
}

// handleTusPatch 追加分片。
//
// 同时接受 PATCH 与「POST + X-HTTP-Method-Override: PATCH」两种形式：
// 有些反向代理/WAF 会直接拦掉 PATCH 方法，客户端改用 POST 就能穿过。
func (s *Server) handleTusPatch(w http.ResponseWriter, r *http.Request) {
	if overridden := r.Header.Get("X-HTTP-Method-Override"); overridden != "" && r.Method != overridden {
		// 只允许覆盖成 PATCH（避免被用来改写成 DELETE 之类）
		if strings.EqualFold(overridden, http.MethodPatch) {
			r.Method = http.MethodPatch
		} else {
			writeProblem(w, http.StatusBadRequest, "不支持的方法覆盖", "只允许覆盖为 PATCH")
			return
		}
	}
	if !s.tusOwned(w, r) {
		return
	}
	s.tus.PatchFile(w, tusSubPath(r))
}

func (s *Server) handleTusDelete(w http.ResponseWriter, r *http.Request) {
	if !s.tusOwned(w, r) {
		return
	}
	id := r.PathValue("id")
	s.tus.DelFile(w, tusSubPath(r))
	_ = s.kv.Del(r.Context(), "upload:"+id)
}

// tusSubPath 把 /api/media/uploads/{id} 改写成 /{id}：
// tusd 的 UnroutedHandler 要求传入的路径已经剥掉 BasePath，否则会把整段当上传 ID。
func tusSubPath(r *http.Request) *http.Request {
	id := r.PathValue("id")
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/" + id
	return r2
}

// tusOwned 校验上传会话存在且归属当前用户（或调用方是管理员）。
func (s *Server) tusOwned(w http.ResponseWriter, r *http.Request) bool {
	id := r.PathValue("id")
	u := userFrom(r)
	state, err := s.loadUploadState(r.Context(), id)
	if err != nil {
		// 弱网排障：HEAD/PATCH 落到这里时说明上传会话已不在（过期/被清理/换了实例）
		s.log.Warn("tus 上传会话不存在", "method", r.Method, "upload_id", id,
			"ua", r.UserAgent(), "host", r.Host)
		writeProblem(w, http.StatusNotFound, "上传会话不存在", "可能已过期或已被取消")
		return false
	}
	if u == nil || (state.OwnerID != "" && state.OwnerID != u.ID && u.Role != "admin") {
		writeProblem(w, http.StatusForbidden, "无权限", "该上传会话不属于当前账号")
		return false
	}
	return true
}

// handleUploadResult 供客户端在传输完成后获取最终 file_id。
func (s *Server) handleUploadResult(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u := userFrom(r)
	state, err := s.loadUploadState(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"upload_id": id, "state": "expired", "received_bytes": 0,
			"error": "上传会话不存在或已过期",
		})
		return
	}
	if u == nil || (state.OwnerID != "" && state.OwnerID != u.ID && u.Role != "admin") {
		writeProblem(w, http.StatusForbidden, "无权限", "该上传会话不属于当前账号")
		return
	}

	resp := map[string]any{
		"upload_id":      state.UploadID,
		"state":          state.State,
		"deduplicated":   state.Deduplicated,
		"received_bytes": state.ReceivedBytes,
	}
	if state.FileID != "" {
		if f, err := s.store.GetFile(r.Context(), state.FileID); err == nil {
			resp["file"] = f
		}
	}
	if state.Error != "" {
		resp["error"] = state.Error
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------------------------------------------------------------- 小文件直传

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

// ---------------------------------------------------------------- 收尾与校验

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
