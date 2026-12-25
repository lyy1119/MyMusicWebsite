// Package api 暴露 HTTP 接口（管理后台为主，后续扩展媒资与歌单）。
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tus/tusd/v2/pkg/handler"

	"github.com/lyy1119/MyMusicWebsite/internal/auth"
	"github.com/lyy1119/MyMusicWebsite/internal/cache"
	"github.com/lyy1119/MyMusicWebsite/internal/config"
	"github.com/lyy1119/MyMusicWebsite/internal/mail"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
	"github.com/lyy1119/MyMusicWebsite/internal/stream"
)

// Version 是构建版本号，由 main 通过 -ldflags 注入后赋值；默认 dev。
// /api/health 会返回它，便于确认线上跑的是哪个构建。
var Version = "dev"

type Server struct {
	// 每个站点共用一个播放开关，热路径无需为选路单独查库。串行保存确保内存状态与提交顺序一致。
	settingsMu sync.Mutex
	hlsEnabled atomic.Bool

	gainTasks sync.WaitGroup
	streams   stream.Pool
	cfg       config.Config
	store     *store.Store
	auth      *auth.Service
	mail      *mail.Sender
	kv        cache.KV
	log       *slog.Logger
	started   time.Time
	tus       *handler.UnroutedHandler
	uploadTmp string
	// gcTrigger / transcodeKick 由 main 注入：用来在入队后立即驱动对应 worker
	gcTrigger     func(ctx context.Context)
	transcodeKick func(ctx context.Context)
	// registerLimiter 注册接口的内存限流（同一 IP 每小时 5 次）
	registerLimiter *ipRateLimiter
	// transcodeMu 保证同一时间只有一个 ffmpeg 转码任务在跑：
	// 周期 worker 与「入队后立即处理」的多个 goroutine 都要先拿这把锁
	transcodeMu sync.Mutex
	// transcodeKickPending 入队后的立即唤醒只保留一个待处理协程（批量重转时避免上千个 goroutine）
	transcodeKickPending atomic.Bool
}

// SetGCTrigger 注入回收协程的立即执行钩子。
func (s *Server) SetGCTrigger(fn func(ctx context.Context)) { s.gcTrigger = fn }

// SetTranscodeKick 注入转码队列的立即唤醒钩子。
func (s *Server) SetTranscodeKick(fn func(ctx context.Context)) { s.transcodeKick = fn }

func New(cfg config.Config, st *store.Store, kv cache.KV, a *auth.Service, m *mail.Sender, log *slog.Logger) (*Server, error) {
	s := &Server{
		cfg: cfg, store: st, kv: kv, auth: a, mail: m, log: log, started: time.Now(),
		registerLimiter: newIPRateLimiter(),
	}
	settings, err := st.GetSettings(context.Background())
	if err != nil {
		return nil, err
	}
	s.hlsEnabled.Store(settings["hls_enabled"] != false)
	if err := s.initUploads(); err != nil {
		return nil, err
	}
	return s, nil
}

// canCreatePlaylist 听众不能自建歌单（只能接收他人分享）。
func (s *Server) canCreatePlaylist(next http.HandlerFunc) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		if u := userFrom(r); u.Role == "audience" {
			writeProblem(w, http.StatusForbidden, "无权限", "听众角色不能创建歌单")
			return
		}
		next(w, r)
	})
}

// canUpload 要求登录且不是听众角色。
func (s *Server) canUpload(next http.HandlerFunc) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		if u := userFrom(r); u.Role == "audience" {
			writeProblem(w, http.StatusForbidden, "无权限", "听众角色不支持上传")
			return
		}
		next(w, r)
	})
}

// Handler 组装路由与中间件。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/config", s.handlePublicConfig)

	mux.HandleFunc("POST /api/auth/request-code", s.handleRequestCode)
	// 公开注册：提交申请，管理员在后台审核
	mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/auth/logout", s.authed(s.handleLogout))

	mux.HandleFunc("POST /api/media/upload", s.canUpload(s.handleSmallUpload))
	mux.HandleFunc("GET /api/media/files", s.canUpload(s.handleListFiles))

	mux.HandleFunc("POST /api/lyrics", s.canUpload(s.handleCreateLyric))
	mux.HandleFunc("GET /api/lyrics", s.authed(s.handleListLyrics))
	mux.HandleFunc("GET /api/lyrics/{id}/download", s.optionalAuth(s.handleLyricDownload))
	mux.HandleFunc("PATCH /api/lyrics/{id}", s.authed(s.handleUpdateLyric))
	mux.HandleFunc("DELETE /api/lyrics/{id}", s.authed(s.handleDeleteLyric))

	mux.HandleFunc("POST /api/media/entries/preview", s.canUpload(s.handlePreviewEntry))
	mux.HandleFunc("POST /api/media/entries", s.canUpload(s.handleCreateEntry))
	mux.HandleFunc("GET /api/media/entries", s.authed(s.handleListEntries))
	mux.HandleFunc("GET /api/media/entries/{id}", s.optionalAuth(s.handleGetEntry))
	mux.HandleFunc("PATCH /api/media/entries/{id}", s.canUpload(s.handleUpdateEntry))
	mux.HandleFunc("DELETE /api/media/entries/{id}", s.canUpload(s.handleDeleteEntry))
	mux.HandleFunc("POST /api/media/entries/batch-delete", s.authed(s.handleBatchDeleteEntries))
	mux.HandleFunc("POST /api/media/entries/batch-update", s.authed(s.handleBatchUpdateEntries))
	mux.HandleFunc("GET /api/media/entries/{id}/cover", s.optionalAuth(s.handleEntryCover))
	mux.HandleFunc("GET /api/media/entries/{id}/lyrics", s.optionalAuth(s.handleEntryLyrics))

	// 单歌曲多 MV：挂载 / 解除挂载
	mux.HandleFunc("GET /api/media/entries/{id}/mvs", s.optionalAuth(s.handleListEntryMVs))
	mux.HandleFunc("POST /api/media/entries/{id}/mvs", s.authed(s.handleLinkEntryMV))
	mux.HandleFunc("DELETE /api/media/entries/{id}/mvs/{mvId}", s.authed(s.handleUnlinkEntryMV))
	mux.HandleFunc("POST /api/media/entries/{id}/cover/regenerate", s.authed(s.handleRegenerateCover))
	mux.HandleFunc("POST /api/media/entries/{id}/cover/extract", s.authed(s.handleExtractCover))
	mux.HandleFunc("POST /api/media/entries/{id}/meta/extract", s.authed(s.handleExtractMeta))
	mux.HandleFunc("POST /api/media/entries/{id}/transcode", s.authed(s.handleRegenerateTranscode))
	mux.HandleFunc("POST /api/media/entries/{id}/source", s.authed(s.handleReplaceSource))
	mux.HandleFunc("GET /api/media/entries/{id}/hls/{kind}/{quality}/{version}/{asset}", s.optionalAuth(s.handleHLS))
	mux.HandleFunc("GET /api/media/entries/{id}/stream", s.optionalAuth(s.handleEntryStream))
	mux.HandleFunc("GET /api/media/entries/{id}/download", s.optionalAuth(s.handleEntryDownload))
	mux.HandleFunc("POST /api/media/uploads", s.canUpload(s.handleTusPost))
	mux.HandleFunc("HEAD /api/media/uploads/{id}", s.authed(s.handleTusHead))
	mux.HandleFunc("PATCH /api/media/uploads/{id}", s.authed(s.handleTusPatch))
	// tus 允许客户端用 POST + X-HTTP-Method-Override: PATCH 代替 PATCH：
	// 部分反向代理/WAF 会拦掉 PATCH，走 POST 能绕过这类中间设备
	mux.HandleFunc("POST /api/media/uploads/{id}", s.authed(s.handleTusPatch))
	mux.HandleFunc("DELETE /api/media/uploads/{id}", s.authed(s.handleTusDelete))
	mux.HandleFunc("GET /api/media/uploads/{id}/result", s.authed(s.handleUploadResult))

	mux.HandleFunc("GET /api/me", s.authed(s.handleGetMe))
	mux.HandleFunc("POST /api/me/history", s.authed(s.handleRecordHistory))
	mux.HandleFunc("GET /api/playlists", s.authed(s.handleListPlaylists))
	mux.HandleFunc("POST /api/playlists", s.canCreatePlaylist(s.handleCreatePlaylist))
	mux.HandleFunc("GET /api/playlists/{id}", s.authed(s.handleGetPlaylist))
	mux.HandleFunc("PATCH /api/playlists/{id}", s.authed(s.handleUpdatePlaylist))
	mux.HandleFunc("DELETE /api/playlists/{id}", s.authed(s.handleDeletePlaylist))
	mux.HandleFunc("POST /api/playlists/{id}/items", s.authed(s.handleAddPlaylistItem))
	mux.HandleFunc("PATCH /api/playlists/{id}/items/{itemId}", s.authed(s.handleUpdatePlaylistItem))
	mux.HandleFunc("DELETE /api/playlists/{id}/items/{itemId}", s.authed(s.handleRemovePlaylistItem))

	mux.HandleFunc("GET /api/me/history", s.authed(s.handleListHistory))
	mux.HandleFunc("DELETE /api/me/history", s.authed(s.handleClearHistory))
	mux.HandleFunc("DELETE /api/me/history/{entryId}", s.authed(s.handleDeleteHistoryItem))
	mux.HandleFunc("PATCH /api/me", s.authed(s.handleUpdateMe))
	mux.HandleFunc("POST /api/me/password", s.authed(s.handleSetPassword))

	mux.HandleFunc("GET /api/registrations", s.adminOnly(s.handleListRegistrations))
	mux.HandleFunc("GET /api/registrations/pending", s.adminOnly(s.handlePendingRegistrations))
	mux.HandleFunc("POST /api/registrations/{id}/approve", s.adminOnly(s.handleApproveRegistration))
	mux.HandleFunc("POST /api/registrations/{id}/reject", s.adminOnly(s.handleRejectRegistration))

	mux.HandleFunc("GET /api/users", s.adminOnly(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.adminOnly(s.handleCreateUser))
	mux.HandleFunc("GET /api/users/{id}", s.adminOnly(s.handleGetUser))
	mux.HandleFunc("PATCH /api/users/{id}", s.adminOnly(s.handleUpdateUser))
	mux.HandleFunc("DELETE /api/users/{id}", s.adminOnly(s.handleDeleteUser))

	mux.HandleFunc("GET /api/admin/settings", s.adminOnly(s.handleGetSettings))
	mux.HandleFunc("PATCH /api/admin/settings", s.adminOnly(s.handleUpdateSettings))
	mux.HandleFunc("GET /api/admin/audit-logs", s.adminOnly(s.handleListAuditLogs))
	mux.HandleFunc("GET /api/admin/stats", s.adminOnly(s.handleStats))
	mux.HandleFunc("GET /api/admin/jobs", s.adminOnly(s.handleListJobs))
	mux.HandleFunc("POST /api/admin/jobs/delete", s.adminOnly(s.handleDeleteJobs))
	mux.HandleFunc("POST /api/admin/jobs/clear-finished", s.adminOnly(s.handleClearFinishedJobs))
	mux.HandleFunc("POST /api/admin/jobs/clear-all", s.adminOnly(s.handleClearAllJobs))
	mux.HandleFunc("POST /api/admin/maintenance/gc", s.adminOnly(s.handleTriggerGC))
	mux.HandleFunc("POST /api/admin/maintenance/loudness", s.adminOnly(s.handleComputeLoudness))
	mux.HandleFunc("POST /api/admin/maintenance/covers", s.adminOnly(s.handleBackfillCovers))
	mux.HandleFunc("POST /api/admin/maintenance/hls", s.adminOnly(s.handleGenerateHLS))
	mux.HandleFunc("POST /api/admin/maintenance/transcode", s.adminOnly(s.handleTranscodeMissing))
	// 测速：判断慢在应用还是网络/代理
	mux.HandleFunc("GET /api/admin/maintenance/speedtest", s.adminOnly(s.handleSpeedTest))

	// 管理后台静态资源（Admin/dist），存在才挂载；生产由 Nginx 托管亦可。
	s.mountStatic(mux)

	return s.recover(s.logRequest(s.cors(mux)))
}

// ---------------------------------------------------------------- 中间件

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.cfg.AdminOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (allowed[origin] || strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers",
				"Authorization,Content-Type,Tus-Resumable,Upload-Length,Upload-Offset,Upload-Metadata,Upload-Defer-Length,X-HTTP-Method-Override")
			w.Header().Set("Access-Control-Expose-Headers",
				"Location,Upload-Offset,Upload-Length,Tus-Resumable,Tus-Version,Tus-Extension")
			// HEAD 用于 tus 的上传进度探测，必须显式允许，否则跨源部署时预检会失败
			w.Header().Set("Access-Control-Allow-Methods", "GET,HEAD,POST,PATCH,DELETE,OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("request", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "dur_ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "value", v, "path", r.URL.Path)
				writeProblem(w, http.StatusInternalServerError, "服务异常", "服务器内部错误，请稍后重试")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder 记录响应状态码用于日志。
//
// 关键：它必须把内层的 ReadFrom / Flush / Unwrap 透出来，否则：
//   - http.ServeContent 无法利用 sendfile 零拷贝，退化成 32 KB 的用户态拷贝
//     （媒体流、封面、下载都走这条路，在 ARM/NAS 这类低算力设备上是明显的吞吐损失）
//   - 流式响应无法及时 flush
//   - http.ResponseController（设置超时/缓冲）失效
type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.written {
		return
	}
	r.written = true
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.written {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(p)
}

// ReadFrom 透出内层的零拷贝能力（net/http 内部会优先使用）。
func (r *statusRecorder) ReadFrom(src io.Reader) (int64, error) {
	if !r.written {
		r.WriteHeader(http.StatusOK)
	}
	if rf, ok := r.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(src)
	}
	return io.Copy(r.ResponseWriter, src)
}

// Flush 透出 Flusher，供流式响应使用。
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 让 http.ResponseController 能拿到原始 ResponseWriter。
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxClaims
)

func userFrom(r *http.Request) *store.User {
	u, _ := r.Context().Value(ctxUser).(*store.User)
	return u
}

func claimsFrom(r *http.Request) *auth.Claims {
	c, _ := r.Context().Value(ctxClaims).(*auth.Claims)
	return c
}

// authed 校验访问令牌并把最新用户写入上下文。
func (s *Server) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, duplicated := bearerToken(r)
		if token == "" {
			// <audio src> / <img src> / 新窗口打开无法自定义请求头，
			// 媒体类只读接口额外接受 ?access_token= 查询参数。
			if isMediaReadPath(r.URL.Path) {
				token = strings.TrimSpace(r.URL.Query().Get("access_token"))
			}
		}
		if duplicated {
			s.log.Warn("Authorization 头重复，已取最后一个令牌", "path", r.URL.Path, "method", r.Method)
		}
		if token == "" {
			writeProblem(w, http.StatusUnauthorized, "未登录", "缺少访问令牌")
			return
		}
		claims, err := s.auth.ParseAccess(r.Context(), token)
		if err != nil {
			s.log.Warn("鉴权失败", "path", r.URL.Path, "method", r.Method, "reason", err.Error())
			writeProblem(w, http.StatusUnauthorized, "登录已失效", "请重新登录")
			return
		}
		if _, revoked := s.revoked(r.Context(), claims.ID); revoked {
			writeProblem(w, http.StatusUnauthorized, "登录已失效", "会话已注销")
			return
		}
		u, err := s.store.GetUser(r.Context(), claims.UserID)
		if errors.Is(err, store.ErrNotFound) {
			writeProblem(w, http.StatusUnauthorized, "账号不存在", "该账号已被删除")
			return
		}
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "服务异常", err.Error())
			return
		}
		if u.Status == "suspended" {
			writeProblem(w, http.StatusForbidden, "账号已停用", "请联系管理员")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, &u)
		ctx = context.WithValue(ctx, ctxClaims, claims)
		next(w, r.WithContext(ctx))
	}
}

// optionalAuth 允许游客访问：有令牌就解析出用户，没有/失效则按游客继续。
// 只用于只读媒体接口，写操作仍然走 authed / canUpload。
func (s *Server) optionalAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, _ := bearerToken(r)
		if token == "" && isMediaReadPath(r.URL.Path) {
			token = strings.TrimSpace(r.URL.Query().Get("access_token"))
		}
		if token != "" {
			if claims, err := s.auth.ParseAccess(r.Context(), token); err == nil {
				if u, err := s.store.GetUser(r.Context(), claims.UserID); err == nil && u.Status != "suspended" {
					ctx := context.WithValue(r.Context(), ctxUser, &u)
					ctx = context.WithValue(ctx, ctxClaims, claims)
					r = r.WithContext(ctx)
				}
			}
		}
		next(w, r)
	}
}

func (s *Server) adminOnly(next http.HandlerFunc) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		if u := userFrom(r); u == nil || u.Role != "admin" {
			writeProblem(w, http.StatusForbidden, "无权限", "该操作仅限管理员")
			return
		}
		next(w, r)
	})
}

func (s *Server) revoked(ctx context.Context, jti string) (string, bool) {
	if jti == "" {
		return "", false
	}
	v, err := s.kv.Get(ctx, "auth:revoked:"+jti)
	if err != nil {
		return "", false
	}
	return v, true
}

// isMediaReadPath 判断是否是需要支持 query token 的媒体只读路径。
// isMediaReadPath 判断哪些只读媒体接口允许用 ?access_token= 查询参数认证。
//
// 这些接口会被直接放在 <audio>/<video>/<img> 的 src 或下载链接里，
// 浏览器发起的是「无 Authorization 头」的导航/子资源请求，只能靠查询参数带令牌。
// 注意 /download 也必须在内，否则点下载会变成 401（浏览器打开一个错误页）。
func isMediaReadPath(path string) bool {
	return strings.HasSuffix(path, "/stream") ||
		strings.HasSuffix(path, "/cover") ||
		strings.HasSuffix(path, "/lyrics") ||
		strings.HasSuffix(path, "/download")
}

// bearerToken 取访问令牌。某些客户端（如 tus-js-client 同时用 headers 选项与
// onBeforeRequest 设置认证头）会把多个值合并成一个头："Bearer a, Bearer b"。
// 这里按逗号拆分并取最后一个，兼容这种不规范但有实际发生的情况。
func bearerToken(r *http.Request) (token string, duplicated bool) {
	raw := strings.Join(r.Header.Values("Authorization"), ",")
	if raw == "" {
		return "", false
	}
	parts := strings.Split(raw, ",")
	count := 0
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if len(part) > 7 && strings.EqualFold(part[:7], "bearer ") {
			token = strings.TrimSpace(part[7:])
			count++
		}
	}
	return token, count > 1
}

// ---------------------------------------------------------------- 响应

type problemBody struct {
	Type   string     `json:"type"`
	Title  string     `json:"title"`
	Status int        `json:"status"`
	Detail string     `json:"detail,omitempty"`
	Errors []fieldErr `json:"errors,omitempty"`
}

type fieldErr struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	writeProblemFields(w, status, title, detail, nil)
}

func writeProblemFields(w http.ResponseWriter, status int, title, detail string, fields []fieldErr) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problemBody{
		Type:  "https://mymusicwebsite.local/problems/" + strings.ToLower(strings.ReplaceAll(title, " ", "-")),
		Title: title, Status: status, Detail: detail, Errors: fields,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func pagination(r *http.Request, defSize int) (page, size int) {
	page = queryInt(r, "page", 1)
	size = queryInt(r, "page_size", defSize)
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = defSize
	}
	return page, size
}

func queryInt(r *http.Request, key string, def int) int {
	v := strings.TrimSpace(r.URL.Query().Get(key))
	if v == "" {
		return def
	}
	var n int
	for _, c := range v {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// mountStatic 托管两个前端：
//   - 主站 PWA（Web/dist）挂在根路径，未命中的路由回落到 index.html
//   - 管理后台（Admin/dist）挂在 /admin/，同样支持深链接回落
//
// 任一个不存在就跳过，方便只跑后端做接口调试。
func (s *Server) mountStatic(mux *http.ServeMux) {
	s.mountSPA(mux, "/admin", s.cfg.AdminDist)
	s.mountSPA(mux, "", s.cfg.WebDist)
}

// mountSPA 把目录 dist 挂到 prefix（"" 表示根路径），并为 SPA 深链接回落 index.html。
func (s *Server) mountSPA(mux *http.ServeMux, prefix, dist string) {
	if dist == "" {
		return
	}
	index := filepath.Join(dist, "index.html")
	if _, err := os.Stat(index); err != nil {
		return
	}

	serveFile := func(w http.ResponseWriter, r *http.Request, rel string) bool {
		candidate := filepath.Join(dist, filepath.Clean("/"+rel))
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			http.ServeFile(w, r, candidate)
			return true
		}
		return false
	}

	if prefix == "" {
		// 根路径：静态资源直出，其余（前端路由）回落到 index.html
		root := func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/admin") {
				http.NotFound(w, r)
				return
			}
			if serveFile(w, r, r.URL.Path) {
				return
			}
			// 前端路由回落：会按路由注入标题/封面等元数据供爬虫读取
			s.serveIndex(w, r, index)
		}
		mux.HandleFunc("GET /{$}", root)
		mux.HandleFunc("GET /{path...}", root)
		return
	}

	mux.HandleFunc("GET "+prefix+"/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		if serveFile(w, r, strings.TrimPrefix(r.URL.Path, prefix+"/")) {
			return
		}
		http.ServeFile(w, r, index)
	})
	mux.HandleFunc("GET "+prefix, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, prefix+"/", http.StatusFound)
	})
}
