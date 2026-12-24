package store

import (
	"context"
	"encoding/json"
)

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
