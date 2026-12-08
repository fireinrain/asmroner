package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			return nil, fmt.Errorf("%w (close: %v)", err, closeErr)
		}
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	return nil
}

// Checkpoint 主动把 WAL 日志合并回主库，降低进程被强制结束时的数据丢失风险。
func (s *Store) Checkpoint(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("checkpoint store: %w", err)
	}
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS works (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL DEFAULT '',
			circle_id TEXT NOT NULL DEFAULT '',
			circle_name TEXT NOT NULL DEFAULT '',
			vas_json TEXT NOT NULL DEFAULT '[]',
			tags_json TEXT NOT NULL DEFAULT '[]',
			release TEXT NOT NULL DEFAULT '',
			dl_count INTEGER NOT NULL DEFAULT 0,
			price INTEGER NOT NULL DEFAULT 0,
			review_count INTEGER NOT NULL DEFAULT 0,
			rate_average REAL NOT NULL DEFAULT 0,
			rate_count INTEGER NOT NULL DEFAULT 0,
			duration INTEGER NOT NULL DEFAULT 0,
			age_category TEXT NOT NULL DEFAULT '',
			has_subtitle INTEGER NOT NULL DEFAULT 0,
			cover_url TEXT NOT NULL DEFAULT '',
			work_json TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_works_title ON works(title)`,
		`CREATE INDEX IF NOT EXISTS idx_works_circle ON works(circle_name)`,
		`CREATE TABLE IF NOT EXISTS history (
			work_id INTEGER NOT NULL,
			track_index INTEGER NOT NULL DEFAULT 0,
			track_path TEXT NOT NULL DEFAULT '',
			track_title TEXT NOT NULL DEFAULT '',
			position_ms INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (work_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_history_updated ON history(updated_at)`,
		// 清空最近播放时，带进度的记录会转存到这里，保证断点续播不因清空列表而丢失。
		`CREATE TABLE IF NOT EXISTS resume_points (
			work_id INTEGER PRIMARY KEY,
			track_index INTEGER NOT NULL DEFAULT 0,
			track_path TEXT NOT NULL DEFAULT '',
			track_title TEXT NOT NULL DEFAULT '',
			position_ms INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0
	)`,
		`CREATE TABLE IF NOT EXISTS listen_stats (
			work_id INTEGER PRIMARY KEY,
			total_seconds INTEGER NOT NULL DEFAULT 0,
			play_count INTEGER NOT NULL DEFAULT 0,
			last_played INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS playlists (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			remote_id TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS playlist_items (
			playlist_id TEXT NOT NULL,
			work_id INTEGER NOT NULL,
			position INTEGER NOT NULL DEFAULT 0,
			added_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (playlist_id, work_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_playlist_items ON playlist_items(playlist_id, position)`,
		`CREATE TABLE IF NOT EXISTS search_history (
			keyword TEXT PRIMARY KEY,
			hits INTEGER NOT NULL DEFAULT 0,
			used_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT ''
		)`,
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate schema: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration: %w", err)
	}
	return nil
}

func nowUnix() int64 { return time.Now().Unix() }

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
