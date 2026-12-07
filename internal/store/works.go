package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/fireinrain/asmroner/internal/api"
)

func (s *Store) UpsertWorks(ctx context.Context, works []api.Work) error {
	if len(works) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upsert works: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO works (
		id, title, circle_id, circle_name, vas_json, tags_json, release, dl_count,
		price, review_count, rate_average, rate_count, duration, age_category,
		has_subtitle, cover_url, work_json, updated_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		title=excluded.title, circle_id=excluded.circle_id, circle_name=excluded.circle_name,
		vas_json=excluded.vas_json, tags_json=excluded.tags_json, release=excluded.release,
		dl_count=excluded.dl_count, price=excluded.price, review_count=excluded.review_count,
		rate_average=excluded.rate_average, rate_count=excluded.rate_count, duration=excluded.duration,
		age_category=excluded.age_category, has_subtitle=excluded.has_subtitle,
		cover_url=excluded.cover_url, work_json=excluded.work_json, updated_at=excluded.updated_at`)
	if err != nil {
		return fmt.Errorf("prepare upsert works: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	now := nowUnix()
	for _, work := range works {
		vasJSON, err := json.Marshal(work.Vas)
		if err != nil {
			return fmt.Errorf("encode vas of work %d: %w", work.ID, err)
		}
		tagsJSON, err := json.Marshal(work.Tags)
		if err != nil {
			return fmt.Errorf("encode tags of work %d: %w", work.ID, err)
		}
		rawJSON, err := json.Marshal(work)
		if err != nil {
			return fmt.Errorf("encode work %d: %w", work.ID, err)
		}
		circleID, circleName := "", ""
		if work.Circle != nil {
			circleID = string(work.Circle.ID)
			circleName = work.Circle.Name
		}
		if _, err := stmt.ExecContext(ctx,
			work.ID, work.DisplayTitle(), circleID, circleName, string(vasJSON), string(tagsJSON),
			work.Release, work.DLCount, work.Price, work.ReviewCount, work.RateAverage,
			work.RateCount, work.Duration, work.AgeCategory, boolInt(work.HasSubtitle),
			work.MainCoverURL, string(rawJSON), now,
		); err != nil {
			return fmt.Errorf("insert work %d: %w", work.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit upsert works: %w", err)
	}
	return nil
}

func (s *Store) CachedWork(ctx context.Context, id uint32) (api.Work, bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT work_json FROM works WHERE id = ?`, id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return api.Work{}, false, nil
		}
		return api.Work{}, false, fmt.Errorf("query work %d: %w", id, err)
	}
	var work api.Work
	if err := json.Unmarshal([]byte(raw), &work); err != nil {
		return api.Work{}, false, fmt.Errorf("decode cached work %d: %w", id, err)
	}
	return work, true, nil
}

func (s *Store) RecentWorks(ctx context.Context, limit int) ([]api.Work, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT work_json FROM works ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent works: %w", err)
	}
	defer func() { _ = rows.Close() }()
	works := make([]api.Work, 0, limit)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan recent work: %w", err)
		}
		var work api.Work
		if err := json.Unmarshal([]byte(raw), &work); err != nil {
			return nil, fmt.Errorf("decode recent work: %w", err)
		}
		works = append(works, work)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recent works: %w", err)
	}
	return works, nil
}

// PlayedWorks 按最近播放时间倒序返回作品，数据源是本地 history 表，与登录态无关。
func (s *Store) PlayedWorks(ctx context.Context, limit int) ([]api.Work, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT h.work_id, COALESCE(w.work_json, ''), h.track_title
		FROM history h LEFT JOIN works w ON w.id = h.work_id
		ORDER BY h.updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query played works: %w", err)
	}
	defer func() { _ = rows.Close() }()
	works := make([]api.Work, 0, limit)
	for rows.Next() {
		var (
			id       uint32
			raw      string
			trackTit string
		)
		if err := rows.Scan(&id, &raw, &trackTit); err != nil {
			return nil, fmt.Errorf("scan played work: %w", err)
		}
		work := api.Work{ID: id}
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &work); err != nil {
				return nil, fmt.Errorf("decode played work: %w", err)
			}
			if work.ID == 0 {
				work.ID = id
			}
		}
		if work.DisplayTitle() == "" {
			work.Title = trackTit
		}
		works = append(works, work)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate played works: %w", err)
	}
	return works, nil
}
