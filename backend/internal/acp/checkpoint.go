package acp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	maxCheckpointBytes = 200 << 20
	keepCheckpoints    = 50
)

var (
	checkpointGitTimeout  = 60 * time.Second
	errCheckpointTooLarge = errors.New("working tree over 200 MB; checkpoint skipped")
	threadIDPattern       = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	threadLocks           sync.Map // thread id -> *sync.Mutex
)

// CheckpointStore is the slice of the store that checkpoints need; the sqlite
// store implements it.
type CheckpointStore interface {
	CheckpointsRoot() string
	AddThreadCheckpoint(storage.ThreadCheckpoint) error
	ListThreadCheckpoints(threadID string) ([]storage.ThreadCheckpoint, error)
	PruneThreadCheckpoints(threadID string, keep int) error
}

// lockThread serialises snapshots and restores of one thread's shadow repo.
func lockThread(threadID string) func() {
	mu, _ := threadLocks.LoadOrStore(threadID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// checkpointGitDir validates the thread id (it becomes a path) and cwd (never
// the filesystem root, the home directory, or a tree holding the shadow repos).
func checkpointGitDir(store CheckpointStore, threadID, cwd string) (string, error) {
	if !threadIDPattern.MatchString(threadID) {
		return "", fmt.Errorf("invalid thread id %q", threadID)
	}
	root, cwd := filepath.Clean(store.CheckpointsRoot()), filepath.Clean(cwd)
	cwd, root = evalExisting(cwd), evalExisting(root)
	home, _ := os.UserHomeDir()
	if cwd == string(filepath.Separator) || cwd == filepath.VolumeName(cwd)+string(filepath.Separator) ||
		(home != "" && cwd == filepath.Clean(home)) || root == cwd || strings.HasPrefix(root, cwd+string(filepath.Separator)) {
		return "", fmt.Errorf("refusing to checkpoint %q", cwd)
	}
	return filepath.Join(store.CheckpointsRoot(), threadID+".git"), nil
}

// evalExisting resolves symlinks in the longest existing prefix of path.
func evalExisting(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(evalExisting(parent), filepath.Base(path))
}

// TakeCheckpoint snapshots the thread's working directory into its shadow git
// repository and records it against the user message that starts the turn.
// Call it when a user turn starts. A tree too large to snapshot, or a failed
// snapshot, is recorded with an empty commit_sha so rewind can refuse to jump
// across it; a failure is also returned.
//
// Limit: pruning drops rows, not commits (each snapshot chains to the last),
// so the shadow repo only shrinks when the thread is deleted.
func TakeCheckpoint(ctx context.Context, store CheckpointStore, threadID, cwd, messageID string) error {
	gitDir, err := checkpointGitDir(store, threadID, cwd)
	if err != nil {
		return err
	}
	defer lockThread(threadID)()
	sha, snapErr := snapshotTree(ctx, gitDir, cwd)
	if snapErr != nil {
		sha = ""
	}
	if err := recordCheckpoint(store, threadID, messageID, sha); err != nil {
		return errors.Join(snapErr, err)
	}
	if errors.Is(snapErr, errCheckpointTooLarge) {
		return nil
	}
	return snapErr
}

func recordCheckpoint(store CheckpointStore, threadID, messageID, sha string) error {
	err := store.AddThreadCheckpoint(storage.ThreadCheckpoint{
		ID: uuid.NewString(), ThreadID: threadID, MessageID: messageID, CommitSHA: sha, CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	return store.PruneThreadCheckpoints(threadID, keepCheckpoints)
}

// DeleteThreadCheckpoints removes the thread's shadow repository. Call it when
// the thread is deleted (the rows go with the thread).
func DeleteThreadCheckpoints(store CheckpointStore, threadID string) error {
	if !threadIDPattern.MatchString(threadID) {
		return fmt.Errorf("invalid thread id %q", threadID)
	}
	defer lockThread(threadID)()
	return os.RemoveAll(filepath.Join(store.CheckpointsRoot(), threadID+".git"))
}

// shadowGit runs git against the shadow repository with cwd as the work tree.
// The environment is rebuilt without any inherited GIT_* variable, user config
// or hooks; the work tree's own .gitignore files are honoured and its .git is
// never touched.
func shadowGit(ctx context.Context, gitDir, cwd string, args ...string) (string, error) {
	full := append([]string{"--no-optional-locks",
		"--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", "core.attributesFile=/dev/null",
		"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "core.quotepath=off",
		"-c", "user.name=Jaz", "-c", "user.email=jaz@localhost"}, args...)
	ctx, cancel := context.WithTimeout(ctx, checkpointGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.WaitDelay = time.Second
	cmd.Dir = cwd
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_DIR="+gitDir, "GIT_WORK_TREE="+cwd, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// snapshotTree commits the current work tree to the shadow repo; the caller
// holds the thread lock.
func snapshotTree(ctx context.Context, gitDir, cwd string) (string, error) {
	// A git that was killed leaves its locks behind. Only this process writes
	// the shadow repo and the thread lock is held, so they are always stale.
	for _, pattern := range []string{"index.lock", "HEAD.lock", "refs/heads/*.lock"} {
		locks, _ := filepath.Glob(filepath.Join(gitDir, pattern))
		for _, lock := range locks {
			if err := os.Remove(lock); err != nil {
				return "", err
			}
		}
	}
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); err != nil {
		if err := os.MkdirAll(gitDir, 0o700); err != nil {
			return "", err
		}
		if _, err := shadowGit(ctx, gitDir, cwd, "init", "-q"); err != nil {
			return "", err
		}
	}
	files, err := shadowGit(ctx, gitDir, cwd, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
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
	if _, err := shadowGit(ctx, gitDir, cwd, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	if _, err := shadowGit(ctx, gitDir, cwd, "commit", "-q", "--allow-empty", "--no-verify", "-m", "checkpoint"); err != nil {
		return "", err
	}
	sha, err := shadowGit(ctx, gitDir, cwd, "rev-parse", "HEAD")
	return strings.TrimSpace(sha), err
}
