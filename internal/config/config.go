// Package config 汇总所有运行期配置。
// 约定：业务配置可由数据库 settings 表覆盖，但基础设施配置（SMTP、存储路径、Redis、JWT 密钥）
// 只认环境变量，避免数据库被拖库后连带泄露投递能力。
package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr         string
	DBPath       string
	MediaRoot    string
	RedisURL     string
	JWTSecret    []byte
	AdminOrigins []string
	DevMode      bool
	AdminDist    string
	WebDist      string
	SMTP         SMTPConfig
}

type SMTPConfig struct {
	Host string
	Port int
	User string
	Pass string
	From string
}

// Load 读取环境变量并给出可用的默认值，保证 `go run .` 零配置可启动。
// 若当前目录存在 .env，会先加载它（已存在的环境变量优先，不被覆盖）。
func Load() Config {
	loadDotEnv(".env")
	cfg := Config{
		Addr:         env("ADDR", ":8080"),
		DBPath:       env("DB_PATH", "./data/app.db"),
		MediaRoot:    env("MEDIA_ROOT", "./data/media"),
		RedisURL:     env("REDIS_URL", ""),
		JWTSecret:    []byte(env("JWT_SECRET", "")),
		AdminOrigins: splitCSV(env("ADMIN_ORIGINS", "http://localhost:5174,http://127.0.0.1:5174")),
		DevMode:      envBool("DEV_MODE", true),
		AdminDist:    env("ADMIN_DIST", "./Admin/dist"),
		WebDist:      env("WEB_DIST", "./Web/dist"),
		SMTP: SMTPConfig{
			Host: env("SMTP_HOST", ""),
			Port: envInt("SMTP_PORT", 465),
			User: env("SMTP_USER", ""),
			Pass: env("SMTP_PASS", ""),
			From: env("SMTP_FROM", ""),
		},
	}
	if cfg.SMTP.From == "" {
		cfg.SMTP.From = cfg.SMTP.User
	}
	return cfg
}

func (c Config) SMTPEnabled() bool {
	return c.SMTP.Host != "" && c.SMTP.User != "" && c.SMTP.Pass != ""
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

// loadDotEnv 解析极简 KEY=VALUE 文件，支持 # 注释与引号；不引入第三方依赖。
func loadDotEnv(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, value)
	}
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
