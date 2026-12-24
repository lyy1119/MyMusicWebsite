package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
	"github.com/tus/tusd/v2/pkg/filestore"
	"github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"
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
