package acp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// ErrCheckpointUnusable means rewind refused a checkpoint without touching files.
var ErrCheckpointUnusable = errors.New("checkpoint unusable")

// RestoreResult lists what a code rewind changed, as paths relative to the cwd.
type RestoreResult struct {
	Restored []string `json:"restored"`
	Deleted  []string `json:"deleted"`
}

// RestoreCheckpointFiles puts the thread's working directory back to the
// checkpoint. It first snapshots the current tree as a "pre-rewind:<id>"
// checkpoint so the rewind can itself be undone, then restores files that were
// modified or deleted since and deletes files created since. Files the
// snapshots ignored (.gitignore) are in neither commit and are never touched.
// The whole plan is built before anything changes; if applying it fails,
// the tree is rolled back to the pre-rewind snapshot.
func RestoreCheckpointFiles(ctx context.Context, store CheckpointStore, threadID, cwd, checkpointID string) (RestoreResult, error) {
	gitDir, err := checkpointGitDir(store, threadID, cwd)
	if err != nil {
		return RestoreResult{}, err
	}
	defer lockThread(threadID)()
	target, err := usableCheckpoint(store, threadID, checkpointID)
	if err != nil {
		return RestoreResult{}, err
	}
	return applyTree(ctx, gitDir, cwd, target.CommitSHA, func(pre string) error {
		return recordCheckpoint(store, threadID, "pre-rewind:"+target.ID, pre)
	})
}

// CheckCheckpointUsable reports whether a code rewind to the checkpoint would
// be accepted, without touching files.
func CheckCheckpointUsable(store CheckpointStore, threadID, id string) error {
	_, err := usableCheckpoint(store, threadID, id)
	return err
}

// usableCheckpoint refuses a checkpoint that has no snapshot or that predates
// the newest skipped or failed snapshot, since files changed unseen after it.
func usableCheckpoint(store CheckpointStore, threadID, id string) (storage.ThreadCheckpoint, error) {
	all, err := store.ListThreadCheckpoints(threadID)
	if err != nil {
		return storage.ThreadCheckpoint{}, err
	}
	target, lastSkipped := -1, -1
	for i, c := range all {
		if c.ID == id {
			target = i
		}
		if c.CommitSHA == "" {
			lastSkipped = i
		}
	}
	switch {
	case target < 0:
		return storage.ThreadCheckpoint{}, fmt.Errorf("%w: not found", ErrCheckpointUnusable)
	case all[target].CommitSHA == "":
		return storage.ThreadCheckpoint{}, fmt.Errorf("%w: no snapshot was taken for it (working tree too large or snapshot failed)", ErrCheckpointUnusable)
	case target < lastSkipped:
		return storage.ThreadCheckpoint{}, fmt.Errorf("%w: a later turn was not snapshotted, so files changed after it cannot be restored safely", ErrCheckpointUnusable)
	}
	return all[target], nil
}

type treeChange struct {
	path    string
	restore bool // else delete
}

// applyTree moves the work tree to target. onPre records the pre-rewind
// snapshot before anything changes; rollbacks pass nil.
func applyTree(ctx context.Context, gitDir, cwd, target string, onPre func(pre string) error) (RestoreResult, error) {
	pre, err := snapshotTree(ctx, gitDir, cwd)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("%w: cannot snapshot current files first: %v", ErrCheckpointUnusable, err)
	}
	if onPre != nil {
		if err := onPre(pre); err != nil {
			return RestoreResult{}, err
		}
	}
	changes, err := planTreeChanges(ctx, gitDir, cwd, target, pre)
	if err != nil {
		return RestoreResult{}, err
	}
	res, err := mutateTree(ctx, gitDir, cwd, target, changes)
	if err != nil && onPre != nil {
		_, rollbackErr := applyTree(ctx, gitDir, cwd, pre, nil)
		return RestoreResult{}, errors.Join(err, rollbackErr)
	}
	return res, err
}

// planTreeChanges diffs target against pre. Added paths exist only in pre and
// are the only deletions; everything else is restored. Submodule entries and
// paths that are directories on disk are skipped.
func planTreeChanges(ctx context.Context, gitDir, cwd, target, pre string) ([]treeChange, error) {
	raw, err := shadowGit(ctx, gitDir, cwd, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", target, pre)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(raw, "\x00")
	var plan []treeChange
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(fields[i]) // :oldmode newmode oldsha newsha status
		path := fields[i+1]
		if len(meta) < 5 || path == "" {
			continue
		}
		if meta[0] == ":160000" || meta[1] == "160000" {
			continue
		}
		if info, err := os.Lstat(filepath.Join(cwd, path)); err == nil && info.IsDir() {
			continue
		}
		plan = append(plan, treeChange{path: path, restore: meta[4][0] != 'A'})
	}
	return plan, nil
}

func mutateTree(ctx context.Context, gitDir, cwd, target string, plan []treeChange) (RestoreResult, error) {
	res := RestoreResult{Restored: []string{}, Deleted: []string{}}
	var restores, deletes []string
	for _, c := range plan {
		if c.restore {
			restores = append(restores, c.path)
		} else {
			deletes = append(deletes, c.path)
		}
	}
	const batch = 200
	for len(restores) > 0 {
		n := min(batch, len(restores))
		args := append([]string{"checkout", target, "--"}, restores[:n]...)
		if _, err := shadowGit(ctx, gitDir, cwd, args...); err != nil {
			return RestoreResult{}, err
		}
		res.Restored = append(res.Restored, restores[:n]...)
		restores = restores[n:]
	}
	root, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return RestoreResult{}, err
	}
	for _, path := range deletes {
		full := filepath.Join(cwd, path)
		// A symlinked parent must not lead the delete outside the work tree.
		if parent, err := filepath.EvalSymlinks(filepath.Dir(full)); err != nil || !strings.HasPrefix(parent+string(filepath.Separator), root+string(filepath.Separator)) {
			if os.IsNotExist(err) {
				continue
			}
			return RestoreResult{}, fmt.Errorf("refusing to delete %s outside the working directory", path)
		}
		if info, err := os.Lstat(full); err == nil && info.IsDir() {
			continue // a restore above turned it into a directory
		}
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return RestoreResult{}, err
		}
		res.Deleted = append(res.Deleted, path)
	}
	return res, nil
}

// ForkMeta is the session/fork `_meta` that makes the Claude adapter fork the
// conversation up to and including the assistant message messageID
// (jetbrains.air.fork, version 1). The fork request itself is
// {sessionId, cwd, additionalDirectories, mcpServers, _meta}; the adapter has
// no `resumeSessionAt` field on session/fork (that is an SDK CLI option).
func ForkMeta(messageID string) map[string]any {
	return map[string]any{"jetbrains": map[string]any{"air": map[string]any{
		"fork": map[string]any{"version": 1, "messageId": messageID},
	}}}
}
