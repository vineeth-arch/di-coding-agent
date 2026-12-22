package registry

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
)

func (s *Service) Import(req ImportRequest) (BackupRecord, []RegistryEntry, error) {
	res, err := s.Consolidate(req)
	if err != nil {
		return res.Backup, res.Imported, err
	}
	if len(res.Errors) > 0 {
		return res.Backup, res.Imported, fmt.Errorf("%s", res.Errors[0].Error)
	}
	return res.Backup, res.Imported, nil
}

func (s *Service) Consolidate(req ImportRequest) (ImportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Scope != "" && req.Scope != ScopeGlobal {
		return ImportResult{}, fmt.Errorf("only shared scope is supported")
	}
	entries, err := s.Discover()
	if err != nil {
		return ImportResult{}, err
	}
	byID := make(map[string]RegistryEntry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	var existingServers []mcpconfig.Server
	serverByNorm := map[string]mcpconfig.Server{}
	if s.mcp != nil {
		if srvs, err := s.mcp.ListMCPServers(); err == nil {
			existingServers = srvs
			for _, srv := range existingServers {
				serverByNorm[normalizeMCPName(srv.Name)] = srv
			}
		}
	}

	selected := make([]RegistryEntry, 0, len(req.EntryIDs))
	seenKeys := map[string]bool{}
	inputs := map[string]mcpconfig.ServerInput{}
	linkedServers := map[string]mcpconfig.Server{}
	var result ImportResult

	for _, id := range req.EntryIDs {
		entry, ok := byID[id]
		if !ok {
			result.Errors = append(result.Errors, ImportError{EntryID: id, Error: "entry not found"})
			continue
		}
		key := string(entry.Kind) + ":" + strings.ToLower(strings.TrimSpace(entry.Name))
		if seenKeys[key] {
			result.Skipped = append(result.Skipped, entry.Name)
			continue
		}
		seenKeys[key] = true
		if entry.Kind != KindSkill && entry.Kind != KindMCP {
			result.Errors = append(result.Errors, ImportError{EntryID: id, Name: entry.Name, Error: fmt.Sprintf("%s runtime import is not supported", entry.Kind)})
			continue
		}
		if filepath.Base(entry.Name) != entry.Name || entry.Name == "." || entry.Name == ".." {
			result.Errors = append(result.Errors, ImportError{EntryID: id, Name: entry.Name, Error: "invalid entry name"})
			continue
		}
		if entry.Imported {
			selected = append(selected, entry)
			continue
		}
		if entry.Kind == KindMCP {
			if s.mcp == nil {
				result.Errors = append(result.Errors, ImportError{EntryID: id, Name: entry.Name, Error: "MCP runtime is unavailable"})
				continue
			}
			if existing, ok := serverByNorm[normalizeMCPName(entry.Name)]; ok {
				linkedServers[id] = existing
				selected = append(selected, entry)
				continue
			}
			input, needsAuth, err := readMCPInput(entry)
			if err != nil {
				result.Errors = append(result.Errors, ImportError{EntryID: id, Name: entry.Name, Error: err.Error()})
				continue
			}
			input.Enabled = !needsAuth
			if needsAuth {
				entry.AuthStatus = "requires_configuration"
			}
			inputs[id] = input
		} else {
			info, err := os.Stat(filepath.Join(entry.SourcePath, "SKILL.md"))
			if err != nil || info.IsDir() {
				result.Errors = append(result.Errors, ImportError{EntryID: id, Name: entry.Name, Error: "skill must contain SKILL.md"})
				continue
			}
		}
		selected = append(selected, entry)
	}

	if len(selected) == 0 && len(result.Errors) > 0 {
		return result, fmt.Errorf("%s", result.Errors[0].Error)
	}

	backup, err := s.createBackup(req.Note)
	if err != nil {
		return result, err
	}
	result.Backup = backup
	state := s.loadState()
	for _, entry := range entries {
		if _, ok := state.Managed[entry.ID]; ok {
			state.Managed[entry.ID] = entry
		}
	}
	snapshot, err := json.Marshal(state)
	if err != nil {
		return result, err
	}
	if err := os.WriteFile(backup.Path+".json", snapshot, 0600); err != nil {
		return result, err
	}
	if state.Managed == nil {
		state.Managed = map[string]RegistryEntry{}
	}
	for _, entry := range selected {
		if entry.Imported {
			entry.Managed = true
			result.Imported = append(result.Imported, entry)
			continue
		}
		if entry.Kind == KindSkill {
			canonicalDst := filepath.Join(s.canonicalSkillsDir(), entry.Name)
			nativeDst := filepath.Join(s.rootDir, "skills", entry.Name)
			if _, err := os.Stat(nativeDst); err == nil {
				entry.InstalledPath = nativeDst
			} else if _, err := os.Stat(canonicalDst); err == nil {
				entry.InstalledPath = canonicalDst
			} else {
				if err := copyPathNonDestructive(entry.SourcePath, canonicalDst); err != nil {
					result.Errors = append(result.Errors, ImportError{EntryID: entry.ID, Name: entry.Name, Error: err.Error()})
					continue
				}
				entry.InstalledPath = canonicalDst
			}
			entry.Enabled = !isSkillDisabled(s.rootDir, entry.Name, entry.InstalledPath)
			entry.ApplicationStatus = "active"
			if !entry.Enabled {
				entry.ApplicationStatus = "disabled"
			}
		} else {
			var server mcpconfig.Server
			if existing, ok := linkedServers[entry.ID]; ok {
				server = existing
			} else {
				input := inputs[entry.ID]
				input.WorkspaceID = "local"
				created, err := s.mcp.CreateMCPServer(input)
				if err != nil {
					result.Errors = append(result.Errors, ImportError{EntryID: entry.ID, Name: entry.Name, Error: err.Error()})
					continue
				}
				server = created
			}
			entry.RuntimeServerID = server.ID
			if err := os.MkdirAll(s.canonicalMCPDir(), 0700); err != nil {
				result.Errors = append(result.Errors, ImportError{EntryID: entry.ID, Name: entry.Name, Error: err.Error()})
				continue
			}
			entry.InstalledPath = filepath.Join(s.canonicalMCPDir(), entry.Name+".json")
			raw, err := json.Marshal(map[string]string{"runtime_server_id": server.ID, "name": entry.Name})
			if err != nil {
				result.Errors = append(result.Errors, ImportError{EntryID: entry.ID, Name: entry.Name, Error: err.Error()})
				continue
			}
			if err := os.WriteFile(entry.InstalledPath, raw, 0600); err != nil {
				result.Errors = append(result.Errors, ImportError{EntryID: entry.ID, Name: entry.Name, Error: err.Error()})
				continue
			}
			entry.Enabled = server.Enabled
			entry.Transport = string(server.Transport)
			entry.ApplicationStatus = "active"
			if !server.Enabled {
				if entry.AuthStatus == "requires_configuration" {
					entry.ApplicationStatus = "requires_auth"
				} else {
					entry.ApplicationStatus = "disabled"
				}
			}
		}
		entry.Imported = true
		entry.Managed = true
		state.Managed[entry.ID] = entry
		if err := s.saveState(state); err != nil {
			return result, err
		}
		result.Imported = append(result.Imported, entry)
	}
	if s.ops != nil && len(result.Imported) > 0 {
		s.ops.RefreshMCP()
	}
	return result, nil
}

func (s *Service) Toggle(entryID string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.Discover()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.ID != entryID {
			continue
		}
		if !entry.Imported {
			return fmt.Errorf("import this entry before changing shared availability")
		}
		switch entry.Kind {
		case KindSkill:
			root, err := filepath.EvalSymlinks(s.rootDir)
			if err != nil {
				return err
			}
			candidates := []string{
				entry.InstalledPath,
				filepath.Join(s.canonicalSkillsDir(), entry.Name),
				filepath.Join(s.rootDir, "skills", entry.Name),
			}
			toggled := 0
			seenDirs := map[string]bool{}
			for _, candidate := range candidates {
				if candidate == "" {
					continue
				}
				path, err := filepath.EvalSymlinks(candidate)
				if err != nil {
					continue
				}
				if seenDirs[path] {
					continue
				}
				seenDirs[path] = true
				rel, err := filepath.Rel(root, path)
				if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
					continue
				}
				marker := filepath.Join(path, ".dicoding-disabled")
				if enabled {
					if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
						return err
					}
				} else if err := os.WriteFile(marker, nil, 0600); err != nil {
					return err
				}
				toggled++
			}
			if toggled == 0 {
				return fmt.Errorf("skill is outside managed root")
			}
			return nil
		case KindMCP:
			return s.toggleMCP(entry.RuntimeServerID, enabled)
		default:
			return fmt.Errorf("%s runtime toggle is not supported", entry.Kind)
		}
	}
	return fmt.Errorf("entry not found")
}

func (s *Service) toggleMCP(id string, enabled bool) error {
	if s.mcp == nil || id == "" {
		return fmt.Errorf("MCP runtime is unavailable")
	}
	servers, err := s.mcp.ListMCPServers()
	if err != nil {
		return err
	}
	for _, server := range servers {
		if server.ID != id {
			continue
		}
		// Update the live record, preserving credentials configured after import.
		input := mcpconfig.ServerInput{WorkspaceID: server.WorkspaceID, Name: server.Name, Transport: server.Transport, URL: server.URL, Command: server.Command, Args: server.Args, Env: server.Env, Enabled: enabled, BearerTokenEnvVar: server.BearerTokenEnvVar, BearerToken: server.BearerToken, Headers: server.Headers, OAuth: server.OAuth}
		if _, err := s.mcp.UpdateMCPServer(id, input); err != nil {
			return err
		}
		if s.ops != nil {
			s.ops.RefreshMCP()
		}
		return nil
	}
	return fmt.Errorf("imported MCP server no longer exists")
}

func (s *Service) Rollback(backupID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.loadState()
	for _, backup := range state.Backups {
		if backup.ID != backupID {
			continue
		}
		raw, err := os.ReadFile(backup.Path + ".json")
		if err != nil {
			return err
		}
		var previous persistedState
		if err := json.Unmarshal(raw, &previous); err != nil {
			return err
		}
		if _, err := os.Stat(backup.Path); err != nil {
			return err
		}
		for id, entry := range state.Managed {
			if entry.RuntimeServerID != "" {
				enabled := false
				if old, ok := previous.Managed[id]; ok {
					enabled = old.Enabled
				}
				if err := s.toggleMCP(entry.RuntimeServerID, enabled); err != nil {
					return err
				}
			}
		}
		canonical := filepath.Join(s.rootDir, "canonical")
		if err := os.RemoveAll(canonical); err != nil {
			return err
		}
		if err := copyPathNonDestructive(backup.Path, canonical); err != nil {
			return err
		}
		previous.Backups = state.Backups
		return s.saveState(previous)
	}
	return fmt.Errorf("backup not found")
}

func readMCPInput(entry RegistryEntry) (mcpconfig.ServerInput, bool, error) {
	raw, err := os.ReadFile(entry.SourcePath)
	if err != nil {
		return mcpconfig.ServerInput{}, false, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return mcpconfig.ServerInput{}, false, err
	}
	key := "mcpServers"
	if entry.SourceAgent == "opencode" {
		key = "mcp"
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(doc[key], &servers); err != nil {
		return mcpconfig.ServerInput{}, false, err
	}
	var source struct {
		Command     json.RawMessage   `json:"command"`
		Args        []string          `json:"args"`
		URL         string            `json:"url"`
		Type        string            `json:"type"`
		Env         map[string]string `json:"env"`
		Environment map[string]string `json:"environment"`
		Headers     map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(servers[entry.Name], &source); err != nil {
		return mcpconfig.ServerInput{}, false, err
	}
	input := mcpconfig.ServerInput{Name: "registry-" + entry.ID + "-" + entry.Name, URL: source.URL, Args: source.Args}
	if entry.SourceAgent == "opencode" {
		var command []string
		if len(source.Command) > 0 {
			if err := json.Unmarshal(source.Command, &command); err != nil {
				return input, false, err
			}
		}
		if len(command) > 0 {
			input.Command, input.Args = command[0], command[1:]
		}
	} else if len(source.Command) > 0 {
		if err := json.Unmarshal(source.Command, &input.Command); err != nil {
			return input, false, err
		}
	}
	if source.Type == "sse" {
		input.Transport = mcpconfig.TransportSSE
	}
	if input.URL != "" {
		parsed, err := url.Parse(input.URL)
		if err != nil || parsed.User != nil || parsed.RawQuery != "" {
			return input, false, fmt.Errorf("credential-bearing or query URLs must be configured manually")
		}
	}
	for _, arg := range input.Args {
		lower := strings.ToLower(arg)
		for _, sensitive := range []string{"token", "secret", "password", "api-key", "api_key", "authorization"} {
			if strings.Contains(lower, sensitive) {
				return input, false, fmt.Errorf("credential-bearing command arguments must be configured manually")
			}
		}
	}
	input, err = mcpconfig.ValidateInput(input)
	return input, len(source.Env)+len(source.Environment)+len(source.Headers) > 0, err
}
