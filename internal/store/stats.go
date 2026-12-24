package store

import (
	"context"
)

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
