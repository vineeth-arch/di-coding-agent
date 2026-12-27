package storage

import "time"

// ThreadCheckpoint is one shadow-git snapshot of a thread's working tree,
// taken when a user turn starts.
type ThreadCheckpoint struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"-"`
	MessageID string    `json:"message_id"`
	CommitSHA string    `json:"commit_sha"`
	CreatedAt time.Time `json:"created_at"`
}
