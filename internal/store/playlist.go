package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/fireinrain/asmroner/internal/api"
)

type Playlist struct {
	ID          string
	Name        string
	Description string
	RemoteID    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (s *Store) Playlists(ctx context.Context) ([]Playlist, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, description, remote_id, created_at, updated_at
		FROM playlists ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query playlists: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Playlist, 0, 8)
	for rows.Next() {
		var p Playlist
		var created, updated int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.RemoteID, &created, &updated); err != nil {
			return nil, fmt.Errorf("scan playlist: %w", err)
		}
		p.CreatedAt = time.Unix(created, 0)
		p.UpdatedAt = time.Unix(updated, 0)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate playlists: %w", err)
	}
	return out, nil
}

func (s *Store) CreatePlaylist(ctx context.Context, id, name, description, remoteID string) error {
	now := nowUnix()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO playlists (id, name, description, remote_id, created_at, updated_at)
		VALUES (?,?,?,?,?,?)`, id, name, description, remoteID, now, now); err != nil {
		return fmt.Errorf("create playlist %q: %w", id, err)
	}
	return nil
}

func (s *Store) RenamePlaylist(ctx context.Context, id, name string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE playlists SET name = ?, updated_at = ? WHERE id = ?`, name, nowUnix(), id); err != nil {
		return fmt.Errorf("rename playlist %q: %w", id, err)
	}
	return nil
}

func (s *Store) DeletePlaylist(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete playlist %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM playlist_items WHERE playlist_id = ?`, id); err != nil {
		return fmt.Errorf("delete playlist items %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM playlists WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete playlist %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete playlist %q: %w", id, err)
	}
	return nil
}

func (s *Store) AddPlaylistWork(ctx context.Context, playlistID string, workID uint32) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO playlist_items (playlist_id, work_id, position, added_at)
		VALUES (?,?,(SELECT COALESCE(MAX(position),0)+1 FROM playlist_items WHERE playlist_id = ?),?)
		ON CONFLICT(playlist_id, work_id) DO NOTHING`,
		playlistID, workID, playlistID, nowUnix())
	if err != nil {
		return fmt.Errorf("add work %d to playlist %q: %w", workID, playlistID, err)
	}
	return nil
}

func (s *Store) RemovePlaylistWork(ctx context.Context, playlistID string, workID uint32) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM playlist_items WHERE playlist_id = ? AND work_id = ?`, playlistID, workID); err != nil {
		return fmt.Errorf("remove work %d from playlist %q: %w", workID, playlistID, err)
	}
	return nil
}

func (s *Store) PlaylistWorkIDs(ctx context.Context, playlistID string) ([]uint32, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT work_id FROM playlist_items WHERE playlist_id = ? ORDER BY position ASC`, playlistID)
	if err != nil {
		return nil, fmt.Errorf("query playlist works %q: %w", playlistID, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]uint32, 0, 16)
	for rows.Next() {
		var id uint32
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan playlist work id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate playlist works %q: %w", playlistID, err)
	}
	return ids, nil
}

func (s *Store) PlaylistWorks(ctx context.Context, playlistID string) ([]api.Work, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT w.work_json FROM playlist_items i
		JOIN works w ON w.id = i.work_id
		WHERE i.playlist_id = ? ORDER BY i.position ASC`, playlistID)
	if err != nil {
		return nil, fmt.Errorf("query playlist works %q: %w", playlistID, err)
	}
	defer func() { _ = rows.Close() }()
	works := make([]api.Work, 0, 16)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan playlist work: %w", err)
		}
		var work api.Work
		if err := json.Unmarshal([]byte(raw), &work); err != nil {
			return nil, fmt.Errorf("decode playlist work: %w", err)
		}
		works = append(works, work)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate playlist works %q: %w", playlistID, err)
	}
	return works, nil
}
