package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	cfg := Load()
	if cfg.Addr != ":8080" {
		t.Fatalf("默认 Addr 不符: %s", cfg.Addr)
	}
	if cfg.DBPath != "./data/app.db" {
		t.Fatalf("默认 DBPath 不符: %s", cfg.DBPath)
	}
	if cfg.MediaRoot != "./data/media" {
		t.Fatalf("默认 MediaRoot 不符: %s", cfg.MediaRoot)
	}
	if !cfg.DevMode {
		t.Fatal("默认应开启 DevMode")
	}
	if cfg.SMTP.Port != 465 {
		t.Fatalf("默认 SMTP 端口不符: %d", cfg.SMTP.Port)
	}
	if cfg.SMTPEnabled() {
		t.Fatal("未配置 SMTP 时应视为未启用")
	}
}

func TestLoadFromEnv(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	t.Setenv("ADDR", "127.0.0.1:9000")
	t.Setenv("DB_PATH", "/tmp/x.db")
	t.Setenv("MEDIA_ROOT", "/tmp/media")
	t.Setenv("DEV_MODE", "false")
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_USER", "bot@example.com")
	t.Setenv("SMTP_PASS", "secret")
	t.Setenv("SMTP_FROM", "noreply@example.com")

	cfg := Load()
	if cfg.Addr != "127.0.0.1:9000" || cfg.DBPath != "/tmp/x.db" || cfg.MediaRoot != "/tmp/media" {
		t.Fatalf("环境变量未生效: %+v", cfg)
	}
	if cfg.DevMode {
		t.Fatal("DEV_MODE=false 应关闭开发模式")
	}
	if !cfg.SMTPEnabled() {
		t.Fatal("SMTP 三项齐全时应视为已启用")
	}
	if cfg.SMTP.From != "noreply@example.com" {
		t.Fatalf("From 未生效: %s", cfg.SMTP.From)
	}
}

func TestSMTPFromFallsBackToUser(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_USER", "bot@example.com")
	t.Setenv("SMTP_PASS", "secret")
	t.Setenv("SMTP_FROM", "")

	cfg := Load()
	if cfg.SMTP.From != "bot@example.com" {
		t.Fatalf("From 应回退到 SMTP_USER，实际 %s", cfg.SMTP.From)
	}
}

func TestLoadDotEnvDoesNotOverrideExisting(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("ADDR=:7000\nDB_PATH=/from/dotenv.db\n"), 0o600); err != nil {
		t.Fatalf("写 .env: %v", err)
	}
	t.Setenv("ADDR", ":9999")

	cfg := Load()
	if cfg.Addr != ":9999" {
		t.Fatalf("已存在的环境变量不应被 .env 覆盖，实际 %s", cfg.Addr)
	}
	if cfg.DBPath != "/from/dotenv.db" {
		t.Fatalf(".env 未加载，实际 %s", cfg.DBPath)
	}
}

func TestSplitCSV(t *testing.T) {
	got := splitCSV(" http://a.cn , http://b.cn ,, ")
	if len(got) != 2 || got[0] != "http://a.cn" || got[1] != "http://b.cn" {
		t.Fatalf("splitCSV 结果不符: %#v", got)
	}
	if got := splitCSV(""); len(got) != 0 {
		t.Fatalf("空串应返回空切片，实际 %#v", got)
	}
}

// chdir 切换工作目录，测试结束后恢复（Load 会读取当前目录的 .env）。
func chdir(t *testing.T, dir string) {
	t.Helper()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
}
