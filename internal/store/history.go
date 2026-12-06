package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type History struct {
	WorkID     uint32
	TrackIndex int
	TrackPath  string
	TrackTitle string
	PositionMS int64
	DurationMS int64
	UpdatedAt  time.Time
}

func (s *Store) SaveHistory(ctx context.Context, h History) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO history
		(work_id, track_index, track_path, track_title, position_ms, duration_ms, updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(work_id) DO UPDATE SET
			track_index=excluded.track_index, track_path=excluded.track_path,
			track_title=excluded.track_title, position_ms=excluded.position_ms,
			duration_ms=excluded.duration_ms, updated_at=excluded.updated_at`,
		h.WorkID, h.TrackIndex, h.TrackPath, h.TrackTitle, h.PositionMS, h.DurationMS, nowUnix())
	if err != nil {
		return fmt.Errorf("save history of work %d: %w", h.WorkID, err)
	}
	return nil
}

func (s *Store) LoadHistory(ctx context.Context, workID uint32) (History, bool, error) {
	h := History{WorkID: workID}
	var updated int64
	err := s.db.QueryRowContext(ctx, `SELECT track_index, track_path, track_title, position_ms, duration_ms, updated_at
		FROM history WHERE work_id = ?`, workID).
		Scan(&h.TrackIndex, &h.TrackPath, &h.TrackTitle, &h.PositionMS, &h.DurationMS, &updated)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return h, false, nil
		}
		return h, false, fmt.Errorf("load history of work %d: %w", workID, err)
	}
	h.UpdatedAt = time.Unix(updated, 0)
	return h, true, nil
}

func (s *Store) ClearHistory(ctx context.Context, workID uint32) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM history WHERE work_id = ?`, workID); err != nil {
		return fmt.Errorf("clear history of work %d: %w", workID, err)
	}
	return nil
}

type ListenStat struct {
	WorkID       uint32
	TotalSeconds int64
	PlayCount    int64
	LastPlayed   time.Time
}

func (s *Store) BumpListen(ctx context.Context, workID uint32, seconds int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO listen_stats (work_id, total_seconds, play_count, last_played)
		VALUES (?,?,1,?)
		ON CONFLICT(work_id) DO UPDATE SET
			total_seconds = total_seconds + excluded.total_seconds,
			play_count = play_count + 1,
			last_played = excluded.last_played`, workID, seconds, nowUnix())
	if err != nil {
		return fmt.Errorf("bump listen stats of work %d: %w", workID, err)
	}
	return nil
}

type TotalStats struct {
	TotalSeconds int64
	PlayCount    int64
	Works        int64
}

func (s *Store) TotalStats(ctx context.Context) (TotalStats, error) {
	var total TotalStats
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(total_seconds),0), COALESCE(SUM(play_count),0), COUNT(*)
		FROM listen_stats`).Scan(&total.TotalSeconds, &total.PlayCount, &total.Works)
	if err != nil {
		return total, fmt.Errorf("load total listen stats: %w", err)
	}
	return total, nil
}

func (s *Store) ListenStats(ctx context.Context, workID uint32) (ListenStat, bool, error) {
	stat := ListenStat{WorkID: workID}
	var lastPlayed int64
	err := s.db.QueryRowContext(ctx, `SELECT total_seconds, play_count, last_played FROM listen_stats WHERE work_id = ?`, workID).
		Scan(&stat.TotalSeconds, &stat.PlayCount, &lastPlayed)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return stat, false, nil
		}
		return stat, false, fmt.Errorf("load listen stats of work %d: %w", workID, err)
	}
	stat.LastPlayed = time.Unix(lastPlayed, 0)
	return stat, true, nil
}
