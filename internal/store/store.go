// Package store 封装 SQLite 访问。schema.sql 是唯一的结构来源，
// 这里只做查询与写入，不重复定义 DDL。
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound  = errors.New("store: not found")
	ErrConflict  = errors.New("store: conflict")
	ErrQuotaFail = errors.New("store: constraint failed")
)

type Store struct{ db *sql.DB }

// Open 打开（必要时创建）数据库文件，并开启外键与 WAL。
//
// 会先确保父目录存在、并真实创建/打开一次数据库文件：
// SQLite 打开路径是惰性的，若目录不可写，直到第一次写操作才会报
// "attempt to write a readonly database"，报错点远离真正的起因。
// 这里提前做一次显式检查，把「目录不存在 / 无写权限」这类问题在启动时就暴露出来。
func Open(path string) (*Store, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建数据库目录 %s 失败（%w）%s", dir, err, writeHint(dir))
		}
	}
	if err := probeWritable(path); err != nil {
		return nil, fmt.Errorf("数据库文件 %s 无法创建或写入（%w）%s", path, err, writeHint(dir))
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite 单写多读：限制写入并发可避免 database is locked。
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(time.Hour)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// Migrate 每次启动都对 schema.sql 做一次幂等执行：
// 建表语句全是 CREATE TABLE IF NOT EXISTS，因此旧库缺失的表/索引/触发器会被自动补齐，
// 之后再跑列级（ALTER）与约束级（重建表）的增量迁移。
func (s *Store) Migrate(ctx context.Context, schema string) error {
	// 旧库可能已有重复中图且索引缺失，先修复再执行含唯一索引的 schema。
	if err := s.repairRelationIndexes(ctx); err != nil {
		return fmt.Errorf("repair relation indexes: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	if err := s.ensureSchemaUpgrades(ctx); err != nil {
		return err
	}
	if err := s.migrateRelationRoles(ctx); err != nil {
		return err
	}
	if err := s.migrateQualityTiers(ctx); err != nil {
		return err
	}
	if err := s.migrateJobQualityTiers(ctx); err != nil {
		return err
	}
	if err := s.migrateUserRoles(ctx); err != nil {
		return err
	}
	if err := s.migrateRegistrationOpen(ctx); err != nil {
		return err
	}
	return s.seedSettings(ctx)
}

func (s *Store) seedSettings(ctx context.Context) error {
	defaults := []struct {
		key, value, desc string
	}{
		{"site_name", `"MyMusicWebsite"`, "站点名称"},
		{"registration_open", `true`, "是否开放注册（关闭后只能由管理员建号）"},
		{"default_upload_limit_bytes", `-1`, "新建用户默认上传配额，-1 表示无限制"},
		{"gc_retention_hours", `24`, "孤儿文件进入 GC 前的保留小时数"},
		{"lyrics_encoding", `"auto"`, "歌词默认编码：auto/utf-8/gb18030/big5/utf-16le/utf-16be"},
		{"guest_access_enabled", `true`, "是否允许未登录游客打开公开作品（分享链接）"},
		{"auto_transcode", `true`, "上传后是否自动转码（生成网页可播放的档位）"},
		{"hls_enabled", "true", "全站播放优先使用 HLS，关闭时使用 HTTP Range"},
		{"stream_limit_enabled", "true", "按实际码率限制播放预读"},
		{"stream_audio_burst_seconds", "10", "音频起播缓冲秒数"},
		{"stream_video_burst_seconds", "5", "视频起播缓冲秒数"},
		{"stream_audio_rate", "1.2", "音频传输倍率"},
		{"stream_video_rate", "1.5", "视频传输倍率"},
		{"loudness_target_lufs", `-16`, "声音平衡的目标响度（LUFS）"},
	}
	for _, d := range defaults {
		if _, err := s.db.ExecContext(ctx,
			`INSERT OR IGNORE INTO settings(key, value, description) VALUES(?,?,?)`,
			d.key, d.value, d.desc); err != nil {
			return err
		}
	}
	return nil
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE CONSTRAINT")
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func strPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

// probeWritable 用一个真实的 O_CREATE|O_RDWR 打开来验证「文件可创建且目录可写」。
// SQLite 的 WAL 会在同目录创建 -wal/-shm，因此这一步同时覆盖了目录写权限。
func probeWritable(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// writeHint 根据当前进程身份给出一条可操作的提示，主要是为了容器场景。
func writeHint(dir string) string {
	uid := os.Getuid()
	if uid == 0 {
		return "（当前以 root 运行，请检查文件系统是否只读）"
	}
	return fmt.Sprintf("；当前进程 UID=%d，请确认目录存在且该用户可写，"+
		"容器部署时常见原因是绑定挂载的宿主机目录属主是 root，"+
		"可在宿主机执行 chown -R %d:%d %s，或使用官方镜像（启动时自动修正 /data 属主）",
		uid, uid, os.Getgid(), dir)
}

// migrateRegistrationOpen 一次性迁移：registration_open 之前只是个不起作用的开关
// （注册接口并未检查它，老库里的值恒为 false）。现在它真正生效了，
// 为了不因为升级而突然关闭注册，这里把老库里的 false 改成 true（只做一次）。
func (s *Store) migrateRegistrationOpen(ctx context.Context) error {
	var done int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM settings WHERE key = 'registration_open_migrated_v1'`).Scan(&done); err != nil {
		return err
	}
	if done > 0 {
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE settings SET value = 'true' WHERE key = 'registration_open' AND value = 'false'`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO settings(key, value, description) VALUES('registration_open_migrated_v1','true','注册开关迁移标记')`)
	return err
}
