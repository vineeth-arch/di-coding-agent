package acp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	maxCheckpointBytes = 200 << 20
	keepCheckpoints    = 50
)

var errCheckpointTooLarge = errors.New("working tree over 200 MB; checkpoint skipped")

// CheckpointStore is the slice of the store that checkpoints need; the sqlite
// store implements it.
type CheckpointStore interface {
	CheckpointsRoot() string
	AddThreadCheckpoint(storage.ThreadCheckpoint) error
	PruneThreadCheckpoints(threadID string, keep int) error
}

// TakeCheckpoint snapshots the thread's working directory into its shadow git
// repository and records it against the user message that starts the turn.
// Call it when a user turn starts; a too-large tree is skipped, not an error.
func TakeCheckpoint(ctx context.Context, store CheckpointStore, threadID, cwd, messageID string) error {
	sha, err := snapshotTree(ctx, filepath.Join(store.CheckpointsRoot(), threadID+".git"), cwd)
	if errors.Is(err, errCheckpointTooLarge) {
		return nil
	}
	if err != nil {
		return err
	}
	err = store.AddThreadCheckpoint(storage.ThreadCheckpoint{
		ID: uuid.NewString(), ThreadID: threadID, MessageID: messageID, CommitSHA: sha, CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	return store.PruneThreadCheckpoints(threadID, keepCheckpoints)
}

// shadowGit runs git against the shadow repository with cwd as the work tree.
// The work tree's own .gitignore files are honoured; its .git is never touched.
func shadowGit(ctx context.Context, gitDir, cwd string, stdin []byte, args ...string) (string, error) {
	full := append([]string{"--git-dir=" + gitDir, "--work-tree=" + cwd,
		"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "core.quotepath=off",
		"-c", "user.name=Jaz", "-c", "user.email=jaz@localhost"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = cwd
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func snapshotTree(ctx context.Context, gitDir, cwd string) (string, error) {
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); err != nil {
		if err := os.MkdirAll(gitDir, 0o700); err != nil {
			return "", err
		}
		if _, err := shadowGit(ctx, gitDir, cwd, nil, "init", "-q"); err != nil {
			return "", err
		}
	}
	files, err := shadowGit(ctx, gitDir, cwd, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return "", err
	}
	var total int64
	for _, name := range strings.Split(files, "\x00") {
		if info, err := os.Lstat(filepath.Join(cwd, name)); name != "" && err == nil {
			total += info.Size()
		}
	}
	if total > maxCheckpointBytes {
		return "", errCheckpointTooLarge
	}
	if _, err := shadowGit(ctx, gitDir, cwd, nil, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	if _, err := shadowGit(ctx, gitDir, cwd, nil, "commit", "-q", "--allow-empty", "--no-verify", "-m", "checkpoint"); err != nil {
		return "", err
	}
	sha, err := shadowGit(ctx, gitDir, cwd, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(sha), err
}
