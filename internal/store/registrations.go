package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// RegistrationRequest 是访客提交的注册申请，由管理员审核。
type RegistrationRequest struct {
	ID           string  `json:"id"`
	Handle       string  `json:"handle"`
	Email        string  `json:"email"`
	Note         *string `json:"note"`
	Status       string  `json:"status"` // pending | approved | rejected
	RejectReason *string `json:"reject_reason"`
	ReviewedBy   *string `json:"reviewed_by"`
	ReviewedAt   *int64  `json:"reviewed_at"`
	CreatedAt    int64   `json:"created_at"`
	UpdatedAt    int64   `json:"updated_at"`
	IP           *string `json:"-"`
	UserAgent    *string `json:"-"`
}

// NewRegistration 是提交注册申请时的入参。
type NewRegistration struct {
	ID        string
	Handle    string
	Email     string
	Note      string
	IP        string
	UserAgent string
}

const registrationColumns = `id, handle, email, note, status, reject_reason,
	reviewed_by, reviewed_at, created_at, updated_at, ip, user_agent`

func scanRegistration(sc interface{ Scan(...any) error }) (RegistrationRequest, error) {
	var r RegistrationRequest
	var note, reason, reviewer, ip, ua sql.NullString
	var reviewedAt sql.NullInt64
	err := sc.Scan(&r.ID, &r.Handle, &r.Email, &note, &r.Status, &reason,
		&reviewer, &reviewedAt, &r.CreatedAt, &r.UpdatedAt, &ip, &ua)
	if err != nil {
		return r, err
	}
	r.Note = strPtr(note)
	r.RejectReason = strPtr(reason)
	r.ReviewedBy = strPtr(reviewer)
	r.ReviewedAt = intPtr(reviewedAt)
	r.IP = strPtr(ip)
	r.UserAgent = strPtr(ua)
	return r, nil
}

// CreateRegistration 写入一条待审申请。
// 同一邮箱或 ID 已有待审申请时返回 ErrConflict。
func (s *Store) CreateRegistration(ctx context.Context, in NewRegistration) (RegistrationRequest, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO registration_requests
		(id, handle, email, note, status, ip, user_agent)
		VALUES (?,?,?,?,'pending',?,?)`,
		in.ID, in.Handle, in.Email, nullStr(in.Note), nullStr(in.IP), nullStr(in.UserAgent))
	if err != nil {
		if isUniqueErr(err) {
			return RegistrationRequest{}, ErrConflict
		}
		return RegistrationRequest{}, err
	}
	return s.GetRegistration(ctx, in.ID)
}

func (s *Store) GetRegistration(ctx context.Context, id string) (RegistrationRequest, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+registrationColumns+` FROM registration_requests WHERE id = ?`, id)
	r, err := scanRegistration(row)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// ListRegistrations 按状态分页列出申请（status 为空表示全部）。
func (s *Store) ListRegistrations(ctx context.Context, status string, page, pageSize int) ([]RegistrationRequest, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	where := ""
	args := []any{}
	if status != "" {
		where = " WHERE status = ?"
		args = append(args, status)
	}

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM registration_requests`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT `+registrationColumns+` FROM registration_requests`+where+
			` ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, created_at DESC
			  LIMIT ? OFFSET ?`,
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]RegistrationRequest, 0, pageSize)
	for rows.Next() {
		r, err := scanRegistration(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// CountPendingRegistrations 返回待审数量（后台角标用）。
func (s *Store) CountPendingRegistrations(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM registration_requests WHERE status = 'pending'`).Scan(&n)
	return n, err
}

// ReviewRegistration 把待审申请标记为通过/拒绝。
// 只有 pending 状态可以被审核，重复审核返回 ErrConflict。
func (s *Store) ReviewRegistration(ctx context.Context, id, status, reason, reviewerID string) error {
	if status != "approved" && status != "rejected" {
		return errors.New("store: 状态只能是 approved 或 rejected")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE registration_requests
		SET status = ?, reject_reason = ?, reviewed_by = ?, reviewed_at = unixepoch(),
		    updated_at = unixepoch()
		WHERE id = ? AND status = 'pending'`,
		status, nullStr(reason), nullStr(reviewerID), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// 不存在 / 已审核过
		if _, err := s.GetRegistration(ctx, id); errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return ErrConflict
	}
	return nil
}

// HasPendingRegistration 判断某邮箱或 ID 是否有待审申请（用于注册接口去重）。
func (s *Store) HasPendingRegistration(ctx context.Context, handle, email string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM registration_requests
		WHERE status = 'pending' AND (email = ? OR handle = ?)`,
		strings.ToLower(email), handle).Scan(&n)
	return n > 0, err
}

// ListAdmins 返回所有管理员（注册提醒要推给他们）。
func (s *Store) ListAdmins(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE role = 'admin' AND status <> 'suspended' ORDER BY handle`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		r, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r.User)
	}
	return out, rows.Err()
}
