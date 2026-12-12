package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/lyy1119/MyMusicWebsite/internal/api"
	"github.com/lyy1119/MyMusicWebsite/internal/auth"
	"github.com/lyy1119/MyMusicWebsite/internal/cache"
	"github.com/lyy1119/MyMusicWebsite/internal/config"
	"github.com/lyy1119/MyMusicWebsite/internal/jobs"
	"github.com/lyy1119/MyMusicWebsite/internal/mail"
	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// version 由 make build 通过 -ldflags "-X main.version=..." 注入。
var version = "dev"

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()
	// 把构建版本号同时暴露给 HTTP 层，/api/health 会返回它
	api.Version = version

	// 启动预检：DB 与媒体目录必须存在且可写，否则直接给出可操作的报错
	if err := ensureWritableDirs(cfg, logger); err != nil {
		logger.Error("启动检查失败", "err", err)
		os.Exit(1)
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		logger.Error("打开数据库失败", "path", cfg.DBPath, "err", err,
			"uid", os.Getuid(), "gid", os.Getgid())
		os.Exit(1)
	}
	defer st.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := st.Migrate(ctx, schemaSQL); err != nil {
		logger.Error("初始化数据库结构失败", "err", err)
		os.Exit(1)
	}

	kv, err := cache.New(cfg.RedisURL)
	if err != nil {
		logger.Error("初始化缓存失败", "err", err)
		os.Exit(1)
	}
	defer kv.Close()
	if cfg.RedisURL == "" {
		logger.Warn("未配置 REDIS_URL，验证码与会话使用进程内存储（仅适合本地开发）")
	}

	authSvc := auth.New(kv, cfg.JWTSecret, !cfg.SMTPEnabled())
	sender := mail.New(cfg.SMTP.Host, cfg.SMTP.Port, cfg.SMTP.User, cfg.SMTP.Pass, cfg.SMTP.From)
	if !sender.Enabled() {
		// 说明缺哪几项，否则「配置不完整」时很难定位为什么没发邮件
		var missing []string
		if cfg.SMTP.Host == "" {
			missing = append(missing, "SMTP_HOST")
		}
		if cfg.SMTP.User == "" {
			missing = append(missing, "SMTP_USER")
		}
		if cfg.SMTP.Pass == "" {
			missing = append(missing, "SMTP_PASS")
		}
		logger.Warn("SMTP 未配置完整，验证码不会发邮件，而是打印在日志里（搜 code=）",
			"missing", strings.Join(missing, ","))
	}

	// 媒体能力自检：Docker 镜像里自带 ffmpeg，本地则可能没有
	if !media.ProbeAvailable() {
		logger.Warn("未找到 ffprobe，上传后的时长/码率等元数据将为空（Docker 镜像内置）")
	}
	if !media.FFmpegAvailable() {
		logger.Warn("未找到 ffmpeg，MV 抽音轨与浏览器兼容转码将不可用（Docker 镜像内置）")
	} else {
		encoder := media.H264Encoder()
		if encoder == "" {
			logger.Warn("ffmpeg 缺少 H.264 编码器，MV 无法转成浏览器通用格式（建议换带 libx264 的构建）")
		} else {
			logger.Info("媒体处理就绪", "ffmpeg", true, "ffprobe", media.ProbeAvailable(), "h264_encoder", encoder)
		}
	}

	if err := seedAdmin(ctx, st, logger, cfg.DBPath); err != nil {
		logger.Error("初始化管理员失败", "err", err)
		os.Exit(1)
	}

	// 后台回收协程：把引用计数归零且过了保留期的物理文件真正删掉
	gcCtx, gcCancel := context.WithCancel(context.Background())
	defer gcCancel()
	gcWorker := jobs.NewGCWorker(st, cfg.MediaRoot, logger)
	go gcWorker.Run(gcCtx)

	srv, err := api.New(cfg, st, kv, authSvc, sender, logger)
	if err != nil {
		logger.Error("初始化 API 失败", "err", err)
		os.Exit(1)
	}
	srv.SetGCTrigger(func(ctx context.Context) { gcWorker.Drain(ctx) })
	srv.SetTranscodeKick(func(ctx context.Context) { srv.DrainTranscode(ctx) })
	go srv.StartTranscodeWorker(gcCtx)
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		// 上传大文件可能持续很久：不设整体读写超时，由 tusd 的 NetworkTimeout 和连接空闲超时兜底。
		ReadTimeout:  0,
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		logger.Info("HTTP 服务已启动", "addr", cfg.Addr, "version", version, "admin_dist", cfg.AdminDist)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("服务异常退出", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("优雅关闭失败", "err", err)
	}
	logger.Info("服务已停止")
}

// seedAdmin 首次部署时随机生成管理员 ID 与密码（Readme 1.1 要求），并落盘一份到 data/。
func seedAdmin(ctx context.Context, st *store.Store, logger *slog.Logger, dbPath string) error {
	n, err := st.CountAdmins(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}

	handle := "admin_" + randHex(3)
	password := randPassword(16)
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := st.CreateUser(ctx, store.User{
		ID:               uuid.NewString(),
		Handle:           handle,
		Email:            handle + "@local.invalid",
		Role:             "admin",
		Status:           "active",
		UploadLimitBytes: -1,
	}, hash)
	if err != nil {
		return err
	}

	credPath := filepath.Join(filepath.Dir(dbPath), "admin_credentials.txt")
	credText := fmt.Sprintf("初始管理员凭证（首次启动自动生成，请登录后立即修改）\n\n用户ID: %s\n邮箱:   %s\n密码:   %s\n生成时间: %s\n",
		user.Handle, user.Email, password, time.Now().Format(time.RFC3339))
	if err := os.MkdirAll(filepath.Dir(credPath), 0o755); err == nil {
		_ = os.WriteFile(credPath, []byte(credText), 0o600)
	}

	logger.Warn("已生成初始管理员账号，请立即登录并修改密码",
		"handle", user.Handle, "password", password, "saved_to", credPath)
	return nil
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func randPassword(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}

// ensureWritableDirs 在启动时确保数据库目录与媒体目录存在且当前用户可写。
// 容器里最常见的问题是「宿主机挂载目录属于 root，而进程以非 root 运行」，
// 这里提前报错并给出 chown 建议，避免用户只看到一个底层 SQLite 错误。
func ensureWritableDirs(cfg config.Config, logger *slog.Logger) error {
	dirs := map[string]string{
		"数据库目录":  filepath.Dir(cfg.DBPath),
		"媒体文件目录": cfg.MediaRoot,
	}
	for label, dir := range dirs {
		if dir == "" || dir == "." {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			logger.Error("无法创建目录", "what", label, "path", dir, "err", err,
				"uid", os.Getuid(), "gid", os.Getgid())
			return fmt.Errorf("%s %s 创建失败: %w", label, dir, err)
		}
		// 用一个临时文件验证真实可写（而不是只看权限位）
		f, err := os.CreateTemp(dir, ".write-probe-*")
		if err != nil {
			logger.Error("目录不可写", "what", label, "path", dir, "err", err,
				"uid", os.Getuid(), "gid", os.Getgid(),
				"hint", fmt.Sprintf("若使用 Docker，请在宿主机执行 chown -R %d:%d <挂载目录>", os.Getuid(), os.Getgid()))
			return fmt.Errorf("%s %s 不可写: %w", label, dir, err)
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		logger.Debug("目录可写", "what", label, "path", dir)
	}
	return nil
}
