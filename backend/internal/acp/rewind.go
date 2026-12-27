package acp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// RestoreCheckpointFiles puts the thread's working directory back to the
// snapshot commit: tracked files are restored and files created after it are
// deleted. Files the snapshot ignored (.gitignore) are left alone.
func RestoreCheckpointFiles(ctx context.Context, store CheckpointStore, threadID, cwd, sha string) error {
	gitDir := filepath.Join(store.CheckpointsRoot(), threadID+".git")
	if _, err := shadowGit(ctx, gitDir, cwd, nil, "add", "-A", "--", "."); err != nil {
		return err
	}
	added, err := shadowGit(ctx, gitDir, cwd, nil, "diff", "--cached", "--name-only", "-z", "--diff-filter=A", sha)
	if err != nil {
		return err
	}
	for _, name := range strings.Split(added, "\x00") {
		if name != "" {
			if err := os.Remove(filepath.Join(cwd, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	files, err := shadowGit(ctx, gitDir, cwd, nil, "ls-tree", "-r", "--name-only", sha)
	if err != nil || strings.TrimSpace(files) == "" {
		return err
	}
	_, err = shadowGit(ctx, gitDir, cwd, nil, "checkout", sha, "--", ".")
	return err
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
