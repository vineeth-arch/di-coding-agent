package acpadapter

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/acp"
)

type adapterSpec struct {
	Adapter  string
	Version  string
	Platform string
	URL      string
	SHA256   string
	Root     string
	Command  string
	Env      map[string]string
}

// relocate is the same launch layout under another installed version.
func (s adapterSpec) relocate(version, root string) adapterSpec {
	move := func(path string) string {
		relative, _ := filepath.Rel(s.Root, path)
		return filepath.Join(root, strings.ReplaceAll(relative, s.Version, version))
	}
	env := map[string]string{}
	for key, value := range s.Env {
		env[key] = move(value)
	}
	s.Version, s.Root, s.Command, s.Env = version, root, move(s.Command), env
	return s
}

func (s adapterSpec) launch() acp.AdapterLaunch {
	return acp.AdapterLaunch{Command: s.Command, Env: s.Env}
}

func (s adapterSpec) executables() []string {
	paths := []string{s.Command}
	for _, value := range s.Env {
		paths = append(paths, value)
	}
	return paths
}

func (s adapterSpec) binDirs() string {
	var dirs []string
	for _, path := range s.executables() {
		dir := filepath.Dir(path)
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}
