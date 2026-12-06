package store

import (
	"context"
	"fmt"
	"time"
)

type SearchEntry struct {
	Keyword string
	Hits    int
	UsedAt  time.Time
}

func (s *Store) RecordSearch(ctx context.Context, keyword string, hits int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO search_history (keyword, hits, used_at) VALUES (?,?,?)
		ON CONFLICT(keyword) DO UPDATE SET hits = excluded.hits, used_at = excluded.used_at`,
		keyword, hits, nowUnix())
	if err != nil {
		return fmt.Errorf("record search %q: %w", keyword, err)
	}
	return nil
}

func (s *Store) SearchHistory(ctx context.Context, limit int) ([]SearchEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT keyword, hits, used_at FROM search_history ORDER BY used_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query search history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]SearchEntry, 0, limit)
	for rows.Next() {
		var e SearchEntry
		var used int64
		if err := rows.Scan(&e.Keyword, &e.Hits, &used); err != nil {
			return nil, fmt.Errorf("scan search history: %w", err)
		}
		e.UsedAt = time.Unix(used, 0)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search history: %w", err)
	}
	return out, nil
}
