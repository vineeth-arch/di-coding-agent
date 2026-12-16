package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gluonfield/jaz/backend/internal/diops"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	settingsNamespace = "dicoding"
	stateKey          = "registry_state"
)

type persistedState struct {
	Disabled map[string]bool `json:"disabled"`
	Backups  []BackupRecord  `json:"backups"`
}

type Service struct {
	homeDir string
	rootDir string
	store   storage.SettingsStorage
	now     func() time.Time
	mcp     MCPStore
	ops     *diops.Late
}

func NewService(homeDir, rootDir string, store storage.SettingsStorage) *Service {
	if strings.TrimSpace(homeDir) == "" {
		homeDir, _ = os.UserHomeDir()
	}
	return &Service{
		homeDir: homeDir,
		rootDir: rootDir,
		store:   store,
		now:     time.Now,
	}
}

func (s *Service) canonicalSkillsDir() string {
	return filepath.Join(s.rootDir, "canonical", "skills")
}

func (s *Service) canonicalMCPDir() string {
	return filepath.Join(s.rootDir, "canonical", "mcp")
}

func (s *Service) backupsDir() string {
	return filepath.Join(s.rootDir, "backups", "registry")
}

func (s *Service) Discover() ([]RegistryEntry, error) {
	state := s.loadState()
	var entries []RegistryEntry

	scanRoots := []struct {
		agent string
		dir   string
		kind  EntryKind
	}{
		{"dicoding", filepath.Join(s.rootDir, "skills"), KindSkill},
		{"dicoding", s.canonicalSkillsDir(), KindSkill},
		{"agents", filepath.Join(s.homeDir, ".agents", "skills"), KindSkill},
		{"claude", filepath.Join(s.homeDir, ".claude", "skills"), KindSkill},
		{"claude", filepath.Join(s.homeDir, ".claude", "commands"), KindCommand},
		{"claude", filepath.Join(s.homeDir, ".claude", "agents"), KindSubagent},
		{"codex", filepath.Join(s.homeDir, ".codex", "skills"), KindSkill},
		{"cursor", filepath.Join(s.homeDir, ".cursor", "skills"), KindSkill},
		{"antigravity", filepath.Join(s.homeDir, ".gemini", "antigravity", "skills"), KindSkill},
		{"jaz", filepath.Join(s.homeDir, ".jaz", "skills"), KindSkill},
	}

	for _, sr := range scanRoots {
		entries = append(entries, s.scanSkillOrCommandDir(sr.agent, sr.dir, sr.kind, state)...)
	}

	entries = append(entries, s.scanPlugins(state)...)
	entries = append(entries, s.scanMCPServersJSON("claude", filepath.Join(s.homeDir, ".claude.json"), state)...)
	entries = append(entries, s.scanMCPServersJSON("cursor", filepath.Join(s.homeDir, ".cursor", "mcp.json"), state)...)
	entries = append(entries, s.scanOpenCodeMCP(state)...)
	entries = append(entries, s.scanMCPServersJSON("antigravity", filepath.Join(s.homeDir, ".gemini", "antigravity", "mcp_config.json"), state)...)

	// Detect duplicate/conflicting skill names across agents.
	byName := map[string][]int{}
	for i := range entries {
		key := string(entries[i].Kind) + ":" + strings.ToLower(entries[i].Name)
		byName[key] = append(byName[key], i)
	}
	for _, idxs := range byName {
		if len(idxs) <= 1 {
			continue
		}
		sources := make([]string, 0, len(idxs))
		for _, idx := range idxs {
			sources = append(sources, entries[idx].SourceAgent)
		}
		for _, idx := range idxs {
			var others []string
			for _, src := range sources {
				if src != entries[idx].SourceAgent {
					others = append(others, src)
				}
			}
			if len(others) > 0 {
				entries[idx].Conflicts = others
			}
		}
	}

	slices.SortFunc(entries, func(a, b RegistryEntry) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.SourceAgent, b.SourceAgent)
	})
	return entries, nil
}

func (s *Service) scanSkillOrCommandDir(agent, dir string, kind EntryKind, state persistedState) []RegistryEntry {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []RegistryEntry
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".") {
			continue
		}
		fullPath := filepath.Join(dir, item.Name())
		info, err := item.Info()
		if err != nil {
			continue
		}
		if kind == KindSkill && !item.IsDir() {
			// Skip non-directory files inside skills root unless markdown.
			if !strings.HasSuffix(strings.ToLower(item.Name()), ".md") {
				continue
			}
		}
		name := strings.TrimSuffix(item.Name(), filepath.Ext(item.Name()))
		desc := readSkillDescription(fullPath)
		id := makeEntryID(string(kind), agent, name, fullPath)
		modTime := info.ModTime().UTC()

		compat := CompatPortable
		providers := []string{"claude", "codex", "antigravity", "opencode", "grok"}
		if agent == "dicoding" {
			compat = CompatNative
		}
		canonicalTarget := filepath.Join(s.canonicalSkillsDir(), name)
		nativeTarget := filepath.Join(s.rootDir, "skills", name)
		_, canonicalErr := os.Stat(canonicalTarget)
		_, nativeErr := os.Stat(nativeTarget)
		imported := agent == "dicoding" || canonicalErr == nil || nativeErr == nil
		installedPath := ""
		if nativeErr == nil {
			installedPath = nativeTarget
		} else if canonicalErr == nil {
			installedPath = canonicalTarget
		}

		entry := RegistryEntry{
			ID:                 id,
			Name:               name,
			Description:        desc,
			Kind:               kind,
			SourceAgent:        agent,
			SourcePath:         fullPath,
			Scope:              ScopeGlobal,
			SupportedProviders: providers,
			AuthStatus:         "not_required",
			Health:             "healthy",
			Compatibility:      compat,
			Enabled:            !state.Disabled[id],
			Imported:           imported,
			InstalledPath:      installedPath,
			LastUpdated:        &modTime,
		}
		out = append(out, entry)
	}
	return out
}

func (s *Service) scanPlugins(state persistedState) []RegistryEntry {
	var out []RegistryEntry
	nativeDir := filepath.Join(s.rootDir, "plugins")
	if items, err := os.ReadDir(nativeDir); err == nil {
		for _, item := range items {
			if !item.IsDir() || strings.HasPrefix(item.Name(), ".") {
				continue
			}
			fullPath := filepath.Join(nativeDir, item.Name())
			id := makeEntryID(string(KindPlugin), "dicoding", item.Name(), fullPath)
			out = append(out, RegistryEntry{
				ID:                 id,
				Name:               item.Name(),
				Kind:               KindPlugin,
				SourceAgent:        "dicoding",
				SourcePath:         fullPath,
				InstalledPath:      fullPath,
				Scope:              ScopeGlobal,
				SupportedProviders: []string{"dicoding", "claude", "codex"},
				AuthStatus:         "not_required",
				Health:             "healthy",
				Compatibility:      CompatNative,
				Enabled:            !state.Disabled[id],
				Imported:           true,
			})
		}
	}

	claudeInstalled := filepath.Join(s.homeDir, ".claude", "plugins", "installed_plugins.json")
	if raw, err := os.ReadFile(claudeInstalled); err == nil {
		var doc struct {
			Plugins map[string][]struct {
				InstallPath string `json:"installPath"`
				Version     string `json:"version"`
			} `json:"plugins"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			for key, installs := range doc.Plugins {
				if len(installs) == 0 || installs[0].InstallPath == "" {
					continue
				}
				name, _, _ := strings.Cut(key, "@")
				if name == "" {
					name = key
				}
				id := makeEntryID(string(KindPlugin), "claude", key, installs[0].InstallPath)
				installedPath := filepath.Join(nativeDir, name)
				_, statErr := os.Stat(installedPath)
				imported := statErr == nil
				if !imported {
					installedPath = ""
				}
				out = append(out, RegistryEntry{
					ID:                 id,
					Name:               name,
					Kind:               KindPlugin,
					SourceAgent:        "claude",
					SourceRepo:         key,
					SourcePath:         installs[0].InstallPath,
					InstalledPath:      installedPath,
					Version:            installs[0].Version,
					Scope:              ScopeGlobal,
					SupportedProviders: []string{"dicoding", "claude", "codex"},
					AuthStatus:         "not_required",
					Health:             "healthy",
					Compatibility:      CompatPortable,
					Enabled:            !state.Disabled[id],
					Imported:           imported,
				})
			}
		}
	}

	out = append(out, s.scanCachedPlugins("codex", filepath.Join(s.homeDir, ".codex", "plugins", "cache"), nativeDir, state)...)
	out = append(out, s.scanCachedPlugins("cursor", filepath.Join(s.homeDir, ".cursor", "plugins", "cache"), nativeDir, state)...)
	out = append(out, s.scanFlatPlugins("antigravity", filepath.Join(s.homeDir, ".gemini", "config", "plugins"), nativeDir, state)...)
	return out
}

func (s *Service) scanCachedPlugins(agent, cacheDir, nativeDir string, state persistedState) []RegistryEntry {
	var out []RegistryEntry
	marketplaces, err := os.ReadDir(cacheDir)
	if err != nil {
		return nil
	}
	for _, mk := range marketplaces {
		if !mk.IsDir() || strings.HasPrefix(mk.Name(), ".") {
			continue
		}
		plugins, err := os.ReadDir(filepath.Join(cacheDir, mk.Name()))
		if err != nil {
			continue
		}
		for _, pl := range plugins {
			if !pl.IsDir() || strings.HasPrefix(pl.Name(), ".") {
				continue
			}
			versions, err := os.ReadDir(filepath.Join(cacheDir, mk.Name(), pl.Name()))
			if err != nil || len(versions) == 0 {
				continue
			}
			fullPath := filepath.Join(cacheDir, mk.Name(), pl.Name(), versions[0].Name())
			id := makeEntryID(string(KindPlugin), agent, pl.Name(), fullPath)
			installedPath := filepath.Join(nativeDir, pl.Name())
			_, statErr := os.Stat(installedPath)
			imported := statErr == nil
			if !imported {
				installedPath = ""
			}
			out = append(out, RegistryEntry{
				ID:                 id,
				Name:               pl.Name(),
				Kind:               KindPlugin,
				SourceAgent:        agent,
				SourceRepo:         pl.Name() + "@" + mk.Name(),
				SourcePath:         fullPath,
				InstalledPath:      installedPath,
				Version:            versions[0].Name(),
				Scope:              ScopeGlobal,
				SupportedProviders: []string{"dicoding", agent, "claude"},
				AuthStatus:         "not_required",
				Health:             "healthy",
				Compatibility:      CompatPortable,
				Enabled:            !state.Disabled[id],
				Imported:           imported,
			})
		}
	}
	return out
}

func (s *Service) scanFlatPlugins(agent, dir, nativeDir string, state persistedState) []RegistryEntry {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []RegistryEntry
	for _, item := range items {
		if !item.IsDir() || strings.HasPrefix(item.Name(), ".") {
			continue
		}
		fullPath := filepath.Join(dir, item.Name())
		id := makeEntryID(string(KindPlugin), agent, item.Name(), fullPath)
		installedPath := filepath.Join(nativeDir, item.Name())
		_, statErr := os.Stat(installedPath)
		imported := statErr == nil
		if !imported {
			installedPath = ""
		}
		out = append(out, RegistryEntry{
			ID:                 id,
			Name:               item.Name(),
			Kind:               KindPlugin,
			SourceAgent:        agent,
			SourcePath:         fullPath,
			InstalledPath:      installedPath,
			Scope:              ScopeGlobal,
			SupportedProviders: []string{"dicoding", agent, "claude"},
			AuthStatus:         "not_required",
			Health:             "healthy",
			Compatibility:      CompatPortable,
			Enabled:            !state.Disabled[id],
			Imported:           imported,
		})
	}
	return out
}

func (s *Service) scanMCPServersJSON(agent, cfgPath string, state persistedState) []RegistryEntry {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	var parsed struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	var out []RegistryEntry
	for name, srv := range parsed.MCPServers {
		id := makeEntryID(string(KindMCP), agent, name, cfgPath)
		compat := CompatPortable
		authStatus := "not_required"
		if len(srv.Env) > 0 || len(srv.Headers) > 0 {
			compat = CompatRequiresAuth
			authStatus = "env_vars_referenced_not_copied"
		}
		out = append(out, RegistryEntry{
			ID:                 id,
			Name:               name,
			Description:        firstNonEmpty(strings.TrimSpace(srv.Command+" "+strings.Join(srv.Args, " ")), srv.URL),
			Kind:               KindMCP,
			SourceAgent:        agent,
			SourcePath:         cfgPath,
			Scope:              ScopeGlobal,
			SupportedProviders: []string{"dicoding", agent, "claude", "codex"},
			AuthStatus:         authStatus,
			Health:             "healthy",
			Compatibility:      compat,
			Enabled:            !state.Disabled[id],
		})
	}
	return out
}

func (s *Service) scanOpenCodeMCP(state persistedState) []RegistryEntry {
	cfgPath := filepath.Join(s.homeDir, ".config", "opencode", "opencode.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	var parsed struct {
		MCP map[string]struct {
			Type    string            `json:"type"`
			Command []string          `json:"command"`
			URL     string            `json:"url"`
			Enabled *bool             `json:"enabled"`
			Env     map[string]string `json:"env"`
		} `json:"mcp"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	var out []RegistryEntry
	for name, srv := range parsed.MCP {
		id := makeEntryID(string(KindMCP), "opencode", name, cfgPath)
		compat := CompatAdapted
		authStatus := "not_required"
		if len(srv.Env) > 0 {
			compat = CompatRequiresAuth
			authStatus = "env_vars_referenced_not_copied"
		}
		out = append(out, RegistryEntry{
			ID:                 id,
			Name:               name,
			Description:        firstNonEmpty(strings.Join(srv.Command, " "), srv.URL),
			Kind:               KindMCP,
			SourceAgent:        "opencode",
			SourcePath:         cfgPath,
			Scope:              ScopeGlobal,
			SupportedProviders: []string{"dicoding", "opencode", "claude", "codex"},
			AuthStatus:         authStatus,
			Health:             "healthy",
			Compatibility:      compat,
			Enabled:            !state.Disabled[id],
		})
	}
	return out
}

// Import copies selected entries non-destructively into ~/.dicoding/canonical after creating a backup.
// Authentication secrets and token values are NEVER copied.
func (s *Service) Import(req ImportRequest) (BackupRecord, []RegistryEntry, error) {
	discovered, err := s.Discover()
	if err != nil {
		return BackupRecord{}, nil, err
	}
	byID := map[string]RegistryEntry{}
	for _, e := range discovered {
		byID[e.ID] = e
	}

	backup, err := s.createBackup(req.Note)
	if err != nil {
		return BackupRecord{}, nil, err
	}

	var imported []RegistryEntry
	for _, id := range req.EntryIDs {
		entry, ok := byID[id]
		if !ok {
			continue
		}
		switch entry.Kind {
		case KindSkill, KindCommand, KindSubagent:
			dst := filepath.Join(s.canonicalSkillsDir(), entry.Name)
			if err := copyPathNonDestructive(entry.SourcePath, dst); err != nil {
				return backup, imported, err
			}
			entry.InstalledPath = dst
			entry.Imported = true
			entry.Compatibility = CompatNative
			imported = append(imported, entry)
		case KindPlugin:
			dst := filepath.Join(s.rootDir, "plugins", entry.Name)
			if err := copyPathNonDestructive(entry.SourcePath, dst); err != nil {
				return backup, imported, err
			}
			entry.InstalledPath = dst
			entry.Imported = true
			entry.Compatibility = CompatNative
			imported = append(imported, entry)
		case KindMCP:
			if err := os.MkdirAll(s.canonicalMCPDir(), 0o700); err != nil {
				return backup, imported, err
			}
			sanitized := map[string]any{
				"name":         entry.Name,
				"source_agent": entry.SourceAgent,
				"description":  entry.Description,
				"auth_note":    "Secrets are not copied automatically; configure credentials locally per provider.",
			}
			raw, _ := json.MarshalIndent(sanitized, "", "  ")
			dst := filepath.Join(s.canonicalMCPDir(), entry.Name+".json")
			if err := os.WriteFile(dst, raw, 0o600); err != nil {
				return backup, imported, err
			}
			entry.InstalledPath = dst
			entry.Imported = true
			imported = append(imported, entry)
		}
	}
	return backup, imported, nil
}

func (s *Service) Rollback(backupID string) error {
	state := s.loadState()
	var target *BackupRecord
	for i := range state.Backups {
		if state.Backups[i].ID == backupID {
			target = &state.Backups[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("backup %q not found", backupID)
	}
	canonical := filepath.Join(s.rootDir, "canonical")
	_ = os.RemoveAll(canonical)
	if _, err := os.Stat(target.Path); os.IsNotExist(err) {
		return os.MkdirAll(canonical, 0o755)
	}
	return copyPathNonDestructive(target.Path, canonical)
}

func (s *Service) Backups() []BackupRecord {
	return s.loadState().Backups
}

func (s *Service) Toggle(entryID string, enabled bool) error {
	state := s.loadState()
	if state.Disabled == nil {
		state.Disabled = map[string]bool{}
	}
	if enabled {
		delete(state.Disabled, entryID)
	} else {
		state.Disabled[entryID] = true
	}
	return s.saveState(state)
}

// ExportRulesync writes portable rulesync-compatible manifests from canonical DI Coding skills.
func (s *Service) ExportRulesync(req ExportRequest) (ExportResult, error) {
	exportDir := filepath.Join(s.rootDir, "rulesync-export")
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		return ExportResult{}, err
	}
	skills := s.scanSkillOrCommandDir("dicoding", s.canonicalSkillsDir(), KindSkill, s.loadState())
	var files []string

	manifest := map[string]any{
		"generator": "di-coding-rulesync-adapter",
		"targets":   req.Targets,
		"skills":    skills,
	}
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	manifestPath := filepath.Join(exportDir, "rulesync.json")
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		return ExportResult{}, err
	}
	files = append(files, manifestPath)

	for _, target := range req.Targets {
		t := strings.ToLower(strings.TrimSpace(target))
		if t == "" {
			continue
		}
		targetDir := filepath.Join(exportDir, t, "skills")
		for _, sk := range skills {
			dst := filepath.Join(targetDir, sk.Name)
			if err := copyPathNonDestructive(sk.SourcePath, dst); err == nil {
				files = append(files, dst)
			}
		}
	}
	return ExportResult{TargetDir: exportDir, Files: files}, nil
}

func (s *Service) createBackup(note string) (BackupRecord, error) {
	now := s.now().UTC()
	id := fmt.Sprintf("bkp_%d", now.UnixNano())
	dst := filepath.Join(s.backupsDir(), id)
	canonical := filepath.Join(s.rootDir, "canonical")
	count := 0
	if _, err := os.Stat(canonical); err == nil {
		if err := copyPathNonDestructive(canonical, dst); err != nil {
			return BackupRecord{}, err
		}
		_ = filepath.WalkDir(dst, func(_ string, d fs.DirEntry, _ error) error {
			if d != nil && !d.IsDir() {
				count++
			}
			return nil
		})
	} else if err := os.MkdirAll(dst, 0o755); err != nil {
		return BackupRecord{}, err
	}
	rec := BackupRecord{ID: id, CreatedAt: now, Path: dst, ItemCount: count, Note: note}
	state := s.loadState()
	state.Backups = append(state.Backups, rec)
	if len(state.Backups) > 30 {
		state.Backups = state.Backups[len(state.Backups)-30:]
	}
	_ = s.saveState(state)
	return rec, nil
}

func (s *Service) loadState() persistedState {
	var state persistedState
	if s.store == nil {
		return state
	}
	setting, err := s.store.LoadSetting(settingsNamespace, stateKey)
	if err != nil {
		return state
	}
	_ = json.Unmarshal(setting.Value, &state)
	return state
}

func (s *Service) saveState(state persistedState) error {
	if s.store == nil {
		return nil
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(settingsNamespace, stateKey, raw)
	return err
}

func readSkillDescription(path string) string {
	candidate := path
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		candidate = filepath.Join(path, "SKILL.md")
	}
	raw, err := os.ReadFile(candidate)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), "description:") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "description:"))
		}
	}
	return ""
}

func copyPathNonDestructive(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func makeEntryID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:8])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
