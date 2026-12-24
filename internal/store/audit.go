package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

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
