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

// SaveHistory 写入播放进度。同一作品的断点只保留最新一份，
// 因此顺手清掉清空最近播放时转存到 resume_points 的旧断点。
func (s *Store) SaveHistory(ctx context.Context, h History) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save history of work %d: %w", h.WorkID, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO history
		(work_id, track_index, track_path, track_title, position_ms, duration_ms, updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(work_id) DO UPDATE SET
			track_index=excluded.track_index, track_path=excluded.track_path,
			track_title=excluded.track_title, position_ms=excluded.position_ms,
			duration_ms=excluded.duration_ms, updated_at=excluded.updated_at`,
		h.WorkID, h.TrackIndex, h.TrackPath, h.TrackTitle, h.PositionMS, h.DurationMS, nowUnix()); err != nil {
		return fmt.Errorf("save history of work %d: %w", h.WorkID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM resume_points WHERE work_id = ?`, h.WorkID); err != nil {
		return fmt.Errorf("save history of work %d: %w", h.WorkID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save history of work %d: %w", h.WorkID, err)
	}
	return nil
}

func (s *Store) LoadHistory(ctx context.Context, workID uint32) (History, bool, error) {
	h, ok, err := s.loadHistoryRow(ctx, "history", workID)
	if err != nil || ok {
		return h, ok, err
	}
	// 清空最近播放后，带进度的记录只留在 resume_points，这里回退读取以保留断点续播。
	return s.loadHistoryRow(ctx, "resume_points", workID)
}

// loadHistoryRow 从指定表读取单条播放进度；表名均为内部常量，不接受外部输入。
func (s *Store) loadHistoryRow(ctx context.Context, table string, workID uint32) (History, bool, error) {
	h := History{WorkID: workID}
	var updated int64
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT track_index, track_path, track_title, position_ms, duration_ms, updated_at
		FROM %s WHERE work_id = ?`, table), workID).
		Scan(&h.TrackIndex, &h.TrackPath, &h.TrackTitle, &h.PositionMS, &h.DurationMS, &updated)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return h, false, nil
		}
		return h, false, fmt.Errorf("load %s of work %d: %w", table, workID, err)
	}
	h.UpdatedAt = time.Unix(updated, 0)
	return h, true, nil
}

func (s *Store) ClearHistory(ctx context.Context, workID uint32) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("clear history of work %d: %w", workID, err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, table := range []string{"history", "resume_points"} {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE work_id = ?`, table), workID); err != nil {
			return fmt.Errorf("clear history of work %d: %w", workID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("clear history of work %d: %w", workID, err)
	}
	return nil
}

// RemovePlayedWork 从最近播放列表移除单个作品，返回该作品是否真的在列表中。
// 与 ClearPlayedWorks 一致：带进度的记录先转存到 resume_points，断点续播不受影响。
func (s *Store) RemovePlayedWork(ctx context.Context, workID uint32) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("remove played work %d: %w", workID, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO resume_points
		(work_id, track_index, track_path, track_title, position_ms, duration_ms, updated_at)
		SELECT work_id, track_index, track_path, track_title, position_ms, duration_ms, updated_at
		FROM history WHERE work_id = ? AND position_ms > 0`, workID); err != nil {
		return false, fmt.Errorf("remove played work %d: %w", workID, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM history WHERE work_id = ?`, workID)
	if err != nil {
		return false, fmt.Errorf("remove played work %d: %w", workID, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("remove played work %d: %w", workID, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("remove played work %d: %w", workID, err)
	}
	return rows > 0, nil
}

// ClearPlayedWorks 清空最近播放列表，返回被清掉的记录数。
// 带播放进度的记录先转存到 resume_points，因此清空列表不会让下次续播回到开头。
func (s *Store) ClearPlayedWorks(ctx context.Context) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("clear played works: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO resume_points
		(work_id, track_index, track_path, track_title, position_ms, duration_ms, updated_at)
		SELECT work_id, track_index, track_path, track_title, position_ms, duration_ms, updated_at
		FROM history WHERE position_ms > 0`); err != nil {
		return 0, fmt.Errorf("clear played works: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM history`)
	if err != nil {
		return 0, fmt.Errorf("clear played works: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("clear played works: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("clear played works: %w", err)
	}
	return rows, nil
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
