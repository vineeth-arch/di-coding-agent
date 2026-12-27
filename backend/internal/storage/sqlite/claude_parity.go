package sqlite

import (
	"path/filepath"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// CheckpointsRoot is where per-thread shadow git directories live.
func (s *Store) CheckpointsRoot() string { return filepath.Join(s.root, "checkpoints") }

func (s *Store) AddThreadCheckpoint(c storage.ThreadCheckpoint) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.Exec(`INSERT INTO thread_checkpoints (id, thread_id, message_id, commit_sha, created_at) VALUES (?, ?, ?, ?, ?)`,
		c.ID, c.ThreadID, c.MessageID, c.CommitSHA, c.CreatedAt.UTC().Format(time.RFC3339Nano))
	return err
}

// ListThreadCheckpoints returns the thread's checkpoints, oldest first.
func (s *Store) ListThreadCheckpoints(threadID string) ([]storage.ThreadCheckpoint, error) {
	rows, err := s.db.Query(`SELECT id, message_id, commit_sha, created_at FROM thread_checkpoints WHERE thread_id = ? ORDER BY created_at, rowid`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []storage.ThreadCheckpoint{}
	for rows.Next() {
		c := storage.ThreadCheckpoint{ThreadID: threadID}
		var at string
		if err := rows.Scan(&c.ID, &c.MessageID, &c.CommitSHA, &at); err != nil {
			return nil, err
		}
		c.CreatedAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// PruneThreadCheckpoints keeps only the newest keep checkpoints of a thread.
func (s *Store) PruneThreadCheckpoints(threadID string, keep int) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.Exec(`DELETE FROM thread_checkpoints WHERE thread_id = ? AND id NOT IN (
		SELECT id FROM thread_checkpoints WHERE thread_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?)`, threadID, threadID, keep)
	return err
}

func (s *Store) ThreadPureMode(threadID string) (bool, error) {
	var on int
	err := s.db.QueryRow(`SELECT pure_mode FROM threads WHERE id = ?`, threadID).Scan(&on)
	return on != 0, err
}

func (s *Store) SetThreadPureMode(threadID string, enabled bool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.Exec(`UPDATE threads SET pure_mode = ? WHERE id = ?`, enabled, threadID)
	return err
}
