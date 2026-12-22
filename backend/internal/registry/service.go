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
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	settingsNamespace = "dicoding"
	stateKey          = "registry_state"
)

type persistedState struct {
	Disabled map[string]bool          `json:"disabled"`
	Backups  []BackupRecord           `json:"backups"`
	Managed  map[string]RegistryEntry `json:"managed,omitempty"`
}

type Service struct {
	mu      sync.Mutex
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

	seen := map[string]bool{}
	managedIDs := map[string]bool{}
	for i := range entries {
		if managed, ok := state.Managed[entries[i].ID]; ok {
			managed.Sources = entries[i].Sources
			managed.Managed = true
			entries[i] = managed
			seen[managed.ID] = true
			managedIDs[managed.ID] = true
		}
		if entries[i].Kind == KindSkill && (entries[i].InstalledPath != "" || entries[i].SourceAgent == "dicoding") {
			entries[i].Managed = true
			entries[i].Enabled = !isSkillDisabled(s.rootDir, entries[i].Name, entries[i].InstalledPath)
			if entries[i].Enabled {
				entries[i].ApplicationStatus = "active"
			} else {
				entries[i].ApplicationStatus = "disabled"
			}
		}
	}
	for id, entry := range state.Managed {
		if !seen[id] {
			entry.Managed = true
			entries = append(entries, entry)
		}
	}
	if s.mcp != nil {
		servers, err := s.mcp.ListMCPServers()
		if err != nil {
			return nil, err
		}
		byID := make(map[string]mcpconfig.Server, len(servers))
		byNorm := make(map[string]mcpconfig.Server, len(servers))
		for _, srv := range servers {
			byID[srv.ID] = srv
			byNorm[normalizeMCPName(srv.Name)] = srv
		}
		matchedServers := map[string]bool{}
		for i := range entries {
			if entries[i].Kind != KindMCP {
				continue
			}
			var srv mcpconfig.Server
			var ok bool
			if entries[i].RuntimeServerID != "" {
				srv, ok = byID[entries[i].RuntimeServerID]
				if !ok {
					entries[i].Enabled = false
					entries[i].ApplicationStatus = "missing"
					continue
				}
			} else {
				srv, ok = byNorm[normalizeMCPName(entries[i].Name)]
			}
			if !ok {
				continue
			}
			matchedServers[srv.ID] = true
			entries[i].RuntimeServerID = srv.ID
			entries[i].Imported = true
			entries[i].Managed = true
			entries[i].Enabled = srv.Enabled
			entries[i].Transport = string(srv.Transport)
			if srv.Enabled {
				entries[i].ApplicationStatus = "active"
			} else if entries[i].AuthStatus == "requires_configuration" {
				entries[i].ApplicationStatus = "requires_auth"
			} else {
				entries[i].ApplicationStatus = "disabled"
			}
		}
		for _, srv := range servers {
			if matchedServers[srv.ID] {
				continue
			}
			norm := normalizeMCPName(srv.Name)
			status := "disabled"
			if srv.Enabled {
				status = "active"
			}
			entries = append(entries, RegistryEntry{
				ID:                 makeEntryID(string(KindMCP), "dicoding", norm, srv.ID),
				Name:               norm,
				Description:        "MCP server configuration",
				Kind:               KindMCP,
				SourceAgent:        "dicoding",
				Sources:            []string{"dicoding"},
				SourcePath:         "mcp_servers:" + srv.ID,
				RuntimeServerID:    srv.ID,
				ApplicationStatus:  status,
				Scope:              ScopeGlobal,
				SupportedProviders: []string{"dicoding", "claude", "codex", "antigravity", "opencode"},
				AuthStatus:         "not_required",
				Health:             "healthy",
				Compatibility:      CompatNative,
				Enabled:            srv.Enabled,
				Imported:           true,
				Managed:            true,
				Transport:          string(srv.Transport),
			})
		}
	}

	entries = consolidateEntries(entries, managedIDs)

	slices.SortFunc(entries, func(a, b RegistryEntry) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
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
		statInfo, statErr := os.Stat(fullPath)
		if statErr != nil {
			continue
		}
		isDir := statInfo.IsDir()
		if kind == KindSkill && !isDir {
			// Skip non-directory files inside skills root unless markdown.
			if !strings.HasSuffix(strings.ToLower(item.Name()), ".md") {
				continue
			}
		}
		if kind == KindSkill && isDir {
			if skInfo, err := os.Stat(filepath.Join(fullPath, "SKILL.md")); err != nil || skInfo.IsDir() {
				continue
			}
		}
		name := strings.TrimSuffix(item.Name(), filepath.Ext(item.Name()))
		desc := readSkillDescription(fullPath)
		id := makeEntryID(string(kind), agent, name, fullPath)
		modTime := statInfo.ModTime().UTC()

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
		managed := kind == KindSkill && (agent == "dicoding" || installedPath != "")

		entry := RegistryEntry{
			ID:                 id,
			Name:               name,
			Description:        desc,
			Kind:               kind,
			SourceAgent:        agent,
			Sources:            []string{agent},
			SourcePath:         fullPath,
			Scope:              ScopeGlobal,
			SupportedProviders: providers,
			AuthStatus:         "not_required",
			Health:             "healthy",
			Compatibility:      compat,
			Enabled:            !state.Disabled[id],
			Imported:           imported,
			Managed:            managed,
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
			Description:        "MCP server configuration",
			Kind:               KindMCP,
			SourceAgent:        agent,
			Sources:            []string{agent},
			SourcePath:         cfgPath,
			Scope:              ScopeGlobal,
			SupportedProviders: []string{"dicoding", agent, "claude", "codex"},
			AuthStatus:         authStatus,
			Health:             "healthy",
			Compatibility:      compat,
			Enabled:            !state.Disabled[id],
			Transport:          inferTransport(srv.Command, srv.URL),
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
			Description:        "MCP server configuration",
			Kind:               KindMCP,
			SourceAgent:        "opencode",
			Sources:            []string{"opencode"},
			SourcePath:         cfgPath,
			Scope:              ScopeGlobal,
			SupportedProviders: []string{"dicoding", "opencode", "claude", "codex"},
			AuthStatus:         authStatus,
			Health:             "healthy",
			Compatibility:      compat,
			Enabled:            !state.Disabled[id],
			Transport:          inferTransport(strings.Join(srv.Command, " "), srv.URL),
		})
	}
	return out
}

func (s *Service) Backups() []BackupRecord {
	return s.loadState().Backups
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
		if t == "" || filepath.Base(t) != t || t == "." || t == ".." {
			return ExportResult{}, fmt.Errorf("invalid export target")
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
	if err := s.saveState(state); err != nil {
		return BackupRecord{}, err
	}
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
	lines := strings.Split(strings.TrimPrefix(string(raw), "\ufeff"), "\n")
	var descLines []string
	inDesc := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" && len(descLines) > 0 {
			break
		}
		if inDesc {
			if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && trimmed != "" {
				descLines = append(descLines, trimmed)
				continue
			}
			break
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(strings.ToLower(key)) == "description" {
			v := strings.TrimSpace(val)
			if v == "|" || v == "|-" || v == ">" || v == ">-" || v == "" {
				inDesc = true
				continue
			}
			return strings.TrimSpace(strings.Trim(v, `"'`))
		}
	}
	return strings.Join(descLines, " ")
}

func copyPathNonDestructive(src, dst string) error {
	resolvedSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(resolvedSrc)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("import destination already exists")
	} else if !os.IsNotExist(err) {
		return err
	}
	if !info.IsDir() {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(resolvedSrc)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	}
	visited := map[string]bool{}
	var copyDir func(curSrc, curDst string) error
	copyDir = func(curSrc, curDst string) error {
		realDir, err := filepath.EvalSymlinks(curSrc)
		if err != nil {
			return err
		}
		if visited[realDir] {
			return nil
		}
		visited[realDir] = true
		if err := os.MkdirAll(curDst, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(realDir)
		if err != nil {
			return err
		}
		for _, d := range entries {
			if d.Name() == ".dicoding-disabled" {
				continue
			}
			sPath := filepath.Join(realDir, d.Name())
			dPath := filepath.Join(curDst, d.Name())
			st, err := os.Stat(sPath)
			if err != nil {
				continue
			}
			if st.IsDir() {
				if err := copyDir(sPath, dPath); err != nil {
					return err
				}
				continue
			}
			data, err := os.ReadFile(sPath)
			if err != nil {
				return err
			}
			if err := os.WriteFile(dPath, data, 0o644); err != nil {
				return err
			}
		}
		return nil
	}
	return copyDir(resolvedSrc, dst)
}

func consolidateEntries(entries []RegistryEntry, managedIDs map[string]bool) []RegistryEntry {
	if len(entries) == 0 {
		return entries
	}
	type group struct {
		items []RegistryEntry
	}
	order := make([]string, 0, len(entries))
	groups := make(map[string]*group, len(entries))
	for _, e := range entries {
		key := string(e.Kind) + ":" + strings.ToLower(strings.TrimSpace(e.Name))
		g, ok := groups[key]
		if !ok {
			g = &group{}
			groups[key] = g
			order = append(order, key)
		}
		g.items = append(g.items, e)
	}
	out := make([]RegistryEntry, 0, len(order))
	for _, key := range order {
		items := groups[key].items
		bestIdx := 0
		bestScore := -1
		for i, item := range items {
			score := entryPriority(item, managedIDs[item.ID])
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		primary := items[bestIdx]
		srcSet := map[string]bool{}
		var sources []string
		addSource := func(s string) {
			s = strings.TrimSpace(s)
			if s == "" || srcSet[s] {
				return
			}
			srcSet[s] = true
			sources = append(sources, s)
		}
		provSet := map[string]bool{}
		var providers []string
		for _, item := range items {
			if len(item.Sources) > 0 {
				for _, s := range item.Sources {
					addSource(s)
				}
			} else {
				addSource(item.SourceAgent)
			}
			for _, p := range item.SupportedProviders {
				if !provSet[p] {
					provSet[p] = true
					providers = append(providers, p)
				}
			}
			if primary.Description == "" && item.Description != "" {
				primary.Description = item.Description
			}
			if primary.InstalledPath == "" && item.InstalledPath != "" {
				primary.InstalledPath = item.InstalledPath
			}
			if primary.RuntimeServerID == "" && item.RuntimeServerID != "" {
				primary.RuntimeServerID = item.RuntimeServerID
				primary.Enabled = item.Enabled
				primary.ApplicationStatus = item.ApplicationStatus
				primary.Imported = true
				primary.Managed = true
			}
			if primary.Transport == "" && item.Transport != "" {
				primary.Transport = item.Transport
			}
			if item.Managed {
				primary.Managed = true
			}
			if item.Imported {
				primary.Imported = true
			}
			if item.SourceAgent == "dicoding" && !item.Enabled {
				primary.Enabled = false
				if primary.ApplicationStatus == "active" {
					primary.ApplicationStatus = "disabled"
				}
			}
		}
		slices.SortFunc(sources, func(a, b string) int {
			if a == "dicoding" && b != "dicoding" {
				return -1
			}
			if b == "dicoding" && a != "dicoding" {
				return 1
			}
			return strings.Compare(a, b)
		})
		primary.Sources = sources
		primary.SupportedProviders = providers
		primary.Conflicts = nil
		out = append(out, primary)
	}
	return out
}

func entryPriority(e RegistryEntry, inState bool) int {
	score := 0
	if inState {
		score += 120
	}
	if e.Managed {
		score += 100
	}
	if e.Imported {
		score += 50
	}
	if e.RuntimeServerID != "" {
		score += 40
	}
	if e.SourceAgent == "dicoding" {
		score += 30
		if strings.Contains(e.SourcePath, string(filepath.Separator)+"canonical"+string(filepath.Separator)) {
			score += 5
		}
	}
	switch e.SourceAgent {
	case "claude":
		score += 20
	case "codex":
		score += 18
	case "antigravity":
		score += 16
	case "opencode":
		score += 14
	case "cursor":
		score += 12
	case "agents":
		score += 10
	}
	if e.Description != "" {
		score += 2
	}
	return score
}

func normalizeMCPName(name string) string {
	n := strings.TrimSpace(name)
	if strings.HasPrefix(n, "registry-") {
		rest := strings.TrimPrefix(n, "registry-")
		if idx := strings.IndexByte(rest, '-'); idx > 0 && idx < len(rest)-1 {
			n = rest[idx+1:]
		}
	}
	return strings.ToLower(n)
}

func inferTransport(command, rawURL string) string {
	if strings.TrimSpace(rawURL) != "" {
		return "streamable_http"
	}
	if strings.TrimSpace(command) != "" {
		return "stdio"
	}
	return ""
}

func isSkillDisabled(rootDir, name, installedPath string) bool {
	candidates := []string{
		installedPath,
		filepath.Join(rootDir, "canonical", "skills", name),
		filepath.Join(rootDir, "skills", name),
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, ".dicoding-disabled")); err == nil {
			return true
		}
	}
	return false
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
