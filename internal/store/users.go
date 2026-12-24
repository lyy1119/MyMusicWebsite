package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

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
