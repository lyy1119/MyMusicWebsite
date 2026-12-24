// Package store 封装 SQLite 访问。schema.sql 是唯一的结构来源，
// 这里只做查询与写入，不重复定义 DDL。
package store

import (
	"context"
	"database/sql"
	"encoding/json"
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

// ---------------------------------------------------------------- 用户

type User struct {
	// PasswordChangeLocked 管理员禁止该用户修改密码（只影响自助改密，管理员仍可代改）
	PasswordChangeLocked bool    `json:"password_change_locked"`
	ID                   string  `json:"id"`
	Handle               string  `json:"handle"`
	Email                string  `json:"email"`
	DisplayName          *string `json:"display_name"`
	Role                 string  `json:"role"`
	Status               string  `json:"status"`
	UploadLimitBytes     int64   `json:"upload_limit_bytes"`
	UploadUsedBytes      int64   `json:"upload_used_bytes"`
	HasPassword          bool    `json:"has_password"`
	TOTPEnabled          bool    `json:"totp_enabled"`
	LastLoginAt          *int64  `json:"last_login_at"`
	CreatedAt            int64   `json:"created_at"`
	UpdatedAt            int64   `json:"updated_at"`
}

type userRow struct {
	User
	passwordHash sql.NullString
}

const userColumns = `id, handle, email, display_name, role, status, password_change_locked,
	upload_limit_bytes, upload_used_bytes, password_hash, totp_enabled,
	last_login_at, created_at, updated_at`

func scanUser(sc interface{ Scan(...any) error }) (userRow, error) {
	var r userRow
	var display sql.NullString
	var lastLogin sql.NullInt64
	var totp int64
	var pwLocked int64
	err := sc.Scan(&r.ID, &r.Handle, &r.Email, &display, &r.Role, &r.Status, &pwLocked,
		&r.UploadLimitBytes, &r.UploadUsedBytes, &r.passwordHash, &totp,
		&lastLogin, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return r, err
	}
	r.PasswordChangeLocked = pwLocked != 0
	if display.Valid {
		v := display.String
		r.DisplayName = &v
	}
	if lastLogin.Valid {
		v := lastLogin.Int64
		r.LastLoginAt = &v
	}
	r.HasPassword = r.passwordHash.Valid && r.passwordHash.String != ""
	r.TOTPEnabled = totp == 1
	return r, nil
}

func (s *Store) CreateUser(ctx context.Context, in User, passwordHash string) (User, error) {
	var hash any
	if passwordHash != "" {
		hash = passwordHash
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users
		(id, handle, email, display_name, role, status, password_hash, upload_limit_bytes)
		VALUES (?,?,?,?,?,?,?,?)`,
		in.ID, in.Handle, in.Email, in.DisplayName, in.Role, in.Status, hash, in.UploadLimitBytes)
	if err != nil {
		if isUniqueErr(err) {
			return User{}, ErrConflict
		}
		return User{}, err
	}
	return s.GetUser(ctx, in.ID)
}

func (s *Store) GetUser(ctx context.Context, id string) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id)
	r, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return r.User, err
}

// GetUserForLogin 返回用户与其密码哈希，供登录校验使用。
func (s *Store) GetUserForLogin(ctx context.Context, identity string) (User, string, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE email = ? OR handle = ? LIMIT 1`,
		identity, identity)
	r, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrNotFound
	}
	if err != nil {
		return User{}, "", err
	}
	return r.User, r.passwordHash.String, nil
}

type UserFilter struct {
	Query    string
	Role     string
	Status   string
	Page     int
	PageSize int
}

func (s *Store) ListUsers(ctx context.Context, f UserFilter) ([]User, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.Query != "" {
		where = append(where, "(handle LIKE ? OR email LIKE ? OR display_name LIKE ?)")
		like := "%" + f.Query + "%"
		args = append(args, like, like, like)
	}
	if f.Role != "" {
		where = append(where, "role = ?")
		args = append(args, f.Role)
	}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}
	q := `SELECT ` + userColumns + ` FROM users WHERE ` + cond +
		` ORDER BY created_at DESC, handle ASC LIMIT ? OFFSET ?`
	rows, err := s.db.QueryContext(ctx, q, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]User, 0, size)
	for rows.Next() {
		r, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r.User)
	}
	return out, total, rows.Err()
}

type UserPatch struct {
	Handle           *string
	DisplayName      *string
	Role             *string
	Status           *string
	UploadLimitBytes *int64
	PasswordHash     *string
	Email            *string
	// PasswordChangeLocked 管理员禁止该用户改密码
	PasswordChangeLocked *bool
}

func (s *Store) UpdateUser(ctx context.Context, id string, p UserPatch) (User, error) {
	sets := []string{"updated_at = unixepoch()"}
	args := []any{}
	if p.Handle != nil {
		sets = append(sets, "handle = ?")
		args = append(args, *p.Handle)
	}
	if p.DisplayName != nil {
		sets = append(sets, "display_name = ?")
		args = append(args, *p.DisplayName)
	}
	if p.Role != nil {
		sets = append(sets, "role = ?")
		args = append(args, *p.Role)
		// 听众不允许上传，CHECK 要求配额必须为 0；这里兜底，避免调用方漏传。
		if *p.Role == "audience" && (p.UploadLimitBytes == nil || *p.UploadLimitBytes != 0) {
			zero := int64(0)
			p.UploadLimitBytes = &zero
		}
	}
	if p.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *p.Status)
	}
	if p.UploadLimitBytes != nil {
		sets = append(sets, "upload_limit_bytes = ?")
		args = append(args, *p.UploadLimitBytes)
	}
	if p.PasswordHash != nil {
		sets = append(sets, "password_hash = ?, password_updated_at = unixepoch()")
		args = append(args, *p.PasswordHash)
	}
	if p.Email != nil {
		sets = append(sets, "email = ?")
		args = append(args, *p.Email)
	}
	if p.PasswordChangeLocked != nil {
		sets = append(sets, "password_change_locked = ?")
		args = append(args, boolToInt(*p.PasswordChangeLocked))
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE users SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		if isUniqueErr(err) {
			return User{}, ErrConflict
		}
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, ErrNotFound
	}
	return s.GetUser(ctx, id)
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) TouchLogin(ctx context.Context, id string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE users SET last_login_at = unixepoch(), status = 'active' WHERE id = ?`, id)
}

func (s *Store) CountAdmins(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&n)
	return n, err
}

// ---------------------------------------------------------------- 设置

// GetSettings 把 settings 表读成扁平 map，值按 JSON 解码（"x" -> string，-1 -> number）。
func (s *Store) GetSettings(ctx context.Context) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		var decoded any
		if err := json.Unmarshal([]byte(v), &decoded); err != nil {
			decoded = v
		}
		out[k] = decoded
	}
	return out, rows.Err()
}

func (s *Store) UpdateSettings(ctx context.Context, values map[string]any, actor string) (map[string]any, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for k, v := range values {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value, updated_by)
			VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value = excluded.value,
			updated_by = excluded.updated_by, updated_at = unixepoch()`, k, string(raw), nullStr(actor)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetSettings(ctx)
}

// ---------------------------------------------------------------- 审计

type AuditLog struct {
	ID         int64   `json:"id"`
	ActorID    *string `json:"actor_id"`
	Action     string  `json:"action"`
	TargetType *string `json:"target_type"`
	TargetID   *string `json:"target_id"`
	DetailJSON any     `json:"detail_json"`
	ClientIP   *string `json:"client_ip"`
	UserAgent  *string `json:"user_agent"`
	CreatedAt  int64   `json:"created_at"`
}

func (s *Store) InsertAudit(ctx context.Context, actor, action, targetType, targetID string, detail any, ip, ua string) {
	raw, _ := json.Marshal(detail)
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_logs(actor_id, action, target_type, target_id, detail_json, client_ip, user_agent)
		VALUES(?,?,?,?,?,?,?)`, nullStr(actor), action, nullStr(targetType), nullStr(targetID), string(raw), nullStr(ip), nullStr(ua))
}

type AuditFilter struct {
	Action     string
	TargetType string
	Page       int
	PageSize   int
}

func (s *Store) ListAuditLogs(ctx context.Context, f AuditFilter) ([]AuditLog, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.Action != "" {
		where = append(where, "action = ?")
		args = append(args, f.Action)
	}
	if f.TargetType != "" {
		where = append(where, "target_type = ?")
		args = append(args, f.TargetType)
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, actor_id, action, target_type, target_id,
		detail_json, client_ip, user_agent, created_at FROM audit_logs WHERE `+cond+
		` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]AuditLog, 0, size)
	for rows.Next() {
		var a AuditLog
		var actor, targetType, targetID, detail, ip, ua sql.NullString
		if err := rows.Scan(&a.ID, &actor, &a.Action, &targetType, &targetID, &detail, &ip, &ua, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		a.ActorID = strPtr(actor)
		a.TargetType = strPtr(targetType)
		a.TargetID = strPtr(targetID)
		a.ClientIP = strPtr(ip)
		a.UserAgent = strPtr(ua)
		if detail.Valid && detail.String != "" {
			var v any
			if json.Unmarshal([]byte(detail.String), &v) == nil {
				a.DetailJSON = v
			}
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// ---------------------------------------------------------------- 统计

type Stats struct {
	Users   StatsUsers   `json:"users"`
	Media   StatsMedia   `json:"media"`
	Storage StatsStorage `json:"storage"`
	Jobs    StatsJobs    `json:"jobs"`
}

type StatsUsers struct {
	Total   int64            `json:"total"`
	ByRole  map[string]int64 `json:"by_role"`
	Pending int64            `json:"pending"`
}

type StatsMedia struct {
	Entries int64 `json:"entries"`
	Songs   int64 `json:"songs"`
	MVs     int64 `json:"mvs"`
}

type StatsStorage struct {
	TotalBytes    int64            `json:"total_bytes"`
	OrphanedBytes int64            `json:"orphaned_bytes"`
	ByKind        map[string]int64 `json:"by_kind"`
}

type StatsJobs struct {
	Queued    int64 `json:"queued"`
	Running   int64 `json:"running"`
	Failed24h int64 `json:"failed_24h"`
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{
		Users:   StatsUsers{ByRole: map[string]int64{"admin": 0, "user": 0, "audience": 0}},
		Storage: StatsStorage{ByKind: map[string]int64{}},
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(status='pending'),0) FROM users`).
		Scan(&st.Users.Total, &st.Users.Pending); err != nil {
		return st, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT role, COUNT(*) FROM users GROUP BY role`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var role string
		var n int64
		if err := rows.Scan(&role, &n); err != nil {
			rows.Close()
			return st, err
		}
		st.Users.ByRole[role] = n
	}
	rows.Close()

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),
		COALESCE(SUM(kind='song'),0), COALESCE(SUM(kind='mv'),0) FROM media_entries`).
		Scan(&st.Media.Entries, &st.Media.Songs, &st.Media.MVs); err != nil {
		return st, err
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes),0),
		COALESCE(SUM(CASE WHEN orphaned_at IS NOT NULL THEN size_bytes ELSE 0 END),0) FROM files`).
		Scan(&st.Storage.TotalBytes, &st.Storage.OrphanedBytes); err != nil {
		return st, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT kind, COALESCE(SUM(size_bytes),0) FROM files GROUP BY kind`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var kind string
		var n int64
		if err := rows.Scan(&kind, &n); err != nil {
			rows.Close()
			return st, err
		}
		st.Storage.ByKind[kind] = n
	}
	rows.Close()

	if err := s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(status='queued'),0),
		COALESCE(SUM(status='running'),0),
		COALESCE(SUM(status='failed' AND created_at > unixepoch() - 86400),0) FROM media_jobs`).
		Scan(&st.Jobs.Queued, &st.Jobs.Running, &st.Jobs.Failed24h); err != nil {
		return st, err
	}
	return st, nil
}

// ---------------------------------------------------------------- 任务

type Job struct {
	ID            string  `json:"id"`
	JobType       string  `json:"job_type"`
	Status        string  `json:"status"`
	EntryID       *string `json:"entry_id"`
	FileID        *string `json:"file_id"`
	TargetQuality *string `json:"target_quality"`
	Attempts      int64   `json:"attempts"`
	MaxAttempts   int64   `json:"max_attempts"`
	LastError     *string `json:"last_error"`
	// Payload 任务参数原文（JSON），管理台用来展示目标对象/变体
	Payload    *string `json:"payload,omitempty"`
	Progress   int64   `json:"progress"`
	CreatedAt  int64   `json:"created_at"`
	StartedAt  *int64  `json:"started_at"`
	FinishedAt *int64  `json:"finished_at"`
}

type JobFilter struct {
	Status   string
	JobType  string
	Page     int
	PageSize int
}

func (s *Store) ListJobs(ctx context.Context, f JobFilter) ([]Job, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	if f.JobType != "" {
		where = append(where, "job_type = ?")
		args = append(args, f.JobType)
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_jobs WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, job_type, status, entry_id, file_id, target_quality,
		attempts, max_attempts, last_error, payload_json, created_at, started_at, finished_at
		FROM media_jobs WHERE `+cond+` ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Job, 0, size)
	for rows.Next() {
		var j Job
		var entryID, fileID, quality, lastErr, payload sql.NullString
		var started, finished sql.NullInt64
		if err := rows.Scan(&j.ID, &j.JobType, &j.Status, &entryID, &fileID, &quality,
			&j.Attempts, &j.MaxAttempts, &lastErr, &payload, &j.CreatedAt, &started, &finished); err != nil {
			return nil, 0, err
		}
		j.EntryID = strPtr(entryID)
		j.FileID = strPtr(fileID)
		j.TargetQuality = strPtr(quality)
		j.LastError = strPtr(lastErr)
		j.Payload = strPtr(payload)
		if started.Valid {
			v := started.Int64
			j.StartedAt = &v
		}
		if finished.Valid {
			v := finished.Int64
			j.FinishedAt = &v
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

// ---------------------------------------------------------------- 运维

// EnqueueGCOrphans 把「无人引用且已过保留期」的文件排进 GC 队列，返回入队数量。
func (s *Store) EnqueueGCOrphans(ctx context.Context, retentionHours int) (int64, error) {
	// 两类都算孤儿：
	//   1) 曾经被引用、后来引用计数归零（orphaned_at 已写入）
	//   2) 生成了但从未被引用（如转码产物在条目删除后才入库），用 created_at 兜底判定
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM files
		WHERE ref_count = 0
		  AND COALESCE(orphaned_at, created_at) <= unixepoch() - ?
		  AND NOT EXISTS (
		    SELECT 1 FROM media_jobs j
		    WHERE j.file_id = files.id AND j.job_type = 'gc_file'
		      AND j.status IN ('queued', 'running')
		  )`, retentionHours*3600)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) == 0 {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var queued int64
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_jobs(id, job_type, file_id, status)
			VALUES(?, 'gc_file', ?, 'queued')`, newID(), id); err != nil {
			return 0, err
		}
		queued++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return queued, nil
}

// ---------------------------------------------------------------- 工具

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

// RequeueRunningJobs 启动时把上次进程遗留的 running 任务重新排队：
// 进程崩溃/被强制重启时正在跑的任务不会自己结束，状态会永远停在 running。
func (s *Store) RequeueRunningJobs(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE media_jobs
		SET status = 'queued', started_at = NULL
		WHERE status = 'running'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteJobs 删除任务队列里的若干任务（按 id）。
// includeRunning=false 时运行中的任务不删（worker 还在用）；不存在的 id 也跳过，
// 返回实际删除数与未删除的 id 列表。
func (s *Store) DeleteJobs(ctx context.Context, ids []string, includeRunning bool) (int, []string, error) {
	deleted := 0
	skipped := make([]string, 0)
	for _, id := range ids {
		if id == "" {
			continue
		}
		var status string
		err := s.db.QueryRowContext(ctx, `SELECT status FROM media_jobs WHERE id = ?`, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			skipped = append(skipped, id)
			continue
		}
		if err != nil {
			return deleted, skipped, err
		}
		if status == "running" && !includeRunning {
			skipped = append(skipped, id)
			continue
		}
		res, err := s.db.ExecContext(ctx, `DELETE FROM media_jobs WHERE id = ?`, id)
		if err != nil {
			return deleted, skipped, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted++
		} else {
			skipped = append(skipped, id)
		}
	}
	return deleted, skipped, nil
}

// DeleteAllJobs 清空任务队列；includeRunning=false 时保留运行中的任务。
// 注意：正在执行的 ffmpeg 不会被中断，只是任务记录被删。
func (s *Store) DeleteAllJobs(ctx context.Context, includeRunning bool) (int64, error) {
	query := `DELETE FROM media_jobs WHERE status <> 'running'`
	if includeRunning {
		query = `DELETE FROM media_jobs`
	}
	res, err := s.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteFinishedJobs 一键清除已完成（succeeded）和失败（failed）的任务；
// includeRunning 时连运行中的任务一起清除。
func (s *Store) DeleteFinishedJobs(ctx context.Context, includeRunning bool) (int64, error) {
	query := `DELETE FROM media_jobs WHERE status IN ('succeeded', 'failed')`
	if includeRunning {
		query = `DELETE FROM media_jobs WHERE status IN ('succeeded', 'failed', 'running')`
	}
	res, err := s.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
