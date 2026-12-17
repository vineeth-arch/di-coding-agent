package devstudio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/diops"
)

const repoDirKey = "devstudio_repo_dir"

// ErrRepoUnset means no Design Insaeit Agent source checkout is known.
var ErrRepoUnset = errors.New("set the Design Insaeit Agent source folder in Studio before proposing improvements")

// SetOps gives the service access to server operations (threads, turn events).
func (s *Service) SetOps(ops *diops.Late) {
	s.ops = ops
	ops.OnTurnFinished(func(id string, failed bool) { go s.turnFinished(id, failed) })
}

// RepoDir resolves the source checkout: DICODING_REPO_DIR, then the saved
// Studio setting, then the constructor's directory if it is a git repo.
// The packaged app runs from its data folder, so this must never assume cwd.
func (s *Service) RepoDir(ctx context.Context) string {
	if env := strings.TrimSpace(os.Getenv("DICODING_REPO_DIR")); env != "" && isSourceRepo(ctx, env) {
		return env
	}
	if s.store != nil {
		if setting, err := s.store.LoadSetting(settingsNamespace, repoDirKey); err == nil {
			var dir string
			if json.Unmarshal(setting.Value, &dir) == nil && isSourceRepo(ctx, dir) {
				return dir
			}
		}
	}
	if s.repoDir != "" && isSourceRepo(ctx, s.repoDir) {
		return s.repoDir
	}
	return ""
}

// isSourceRepo reports whether dir is a git checkout of this app.
func isSourceRepo(ctx context.Context, dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" || !isGitRepo(ctx, dir) {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "backend", "cmd", "jaz"))
	return err == nil
}

func (s *Service) SetRepo(ctx context.Context, dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if !isSourceRepo(ctx, dir) {
		return "", errors.New("folder must be the app source checkout containing backend/cmd/jaz")
	}
	if s.store == nil {
		return "", errors.New("settings storage unavailable")
	}
	raw, _ := json.Marshal(dir)
	_, err = s.store.SaveSetting(settingsNamespace, repoDirKey, raw)
	return dir, err
}
