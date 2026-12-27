package acpadapter

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// previous returns the most recently installed other version that has the pinned launch layout.
// It was checked against its own pin when it was installed.
func (m *Manager) previous(spec adapterSpec) (adapterSpec, bool) {
	root := m.adapterRoot(spec.Adapter)
	versions, err := os.ReadDir(root)
	if err != nil {
		return adapterSpec{}, false
	}
	var best adapterSpec
	var newest time.Time
	for _, version := range versions {
		name := version.Name()
		dir := filepath.Join(root, name, spec.Platform)
		info, err := os.Stat(dir)
		if name == spec.Version || strings.HasPrefix(name, ".") || err != nil || !info.ModTime().After(newest) {
			continue
		}
		if old := spec.relocate(name, dir); m.installed(old) {
			best, newest = old, info.ModTime()
		}
	}
	return best, best.Version != ""
}

func (m *Manager) QueueUpgrade(name string) (bool, error) {
	spec, err := m.resolveSpec(name)
	if err != nil || m.installed(spec) {
		return false, nil
	}
	root := m.adapterRoot(name)
	versions, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, version := range versions {
		if !version.IsDir() || version.Name() == spec.Version {
			continue
		}
		// The installer only publishes this platform directory after extraction and verification.
		if info, err := os.Stat(filepath.Join(root, version.Name(), spec.Platform)); err == nil && info.IsDir() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if _, ok := m.status[name]; ok {
				return false, nil
			}
			m.status[name] = activeStatus(spec, StageQueued)
			return true, nil
		}
	}
	return false, nil
}
