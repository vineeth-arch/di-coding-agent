package registry

import "time"

type EntryKind string

const (
	KindSkill    EntryKind = "skill"
	KindMCP      EntryKind = "mcp_server"
	KindCommand  EntryKind = "command"
	KindPrompt   EntryKind = "prompt"
	KindPlugin   EntryKind = "plugin"
	KindWorkflow EntryKind = "workflow"
	KindSubagent EntryKind = "subagent"
)

type Compatibility string

const (
	CompatNative          Compatibility = "native"
	CompatPortable        Compatibility = "portable"
	CompatAdapted         Compatibility = "adapted"
	CompatRequiresAuth    Compatibility = "requires_auth"
	CompatRequiresRestart Compatibility = "requires_restart"
	CompatUnsupported     Compatibility = "unsupported"
	CompatUnknown         Compatibility = "unknown"
)

type Scope string

const (
	ScopeGlobal  Scope = "global"
	ScopeProject Scope = "project"
	ScopeAgent   Scope = "agent"
)

type RegistryEntry struct {
	RuntimeServerID     string        `json:"runtime_server_id,omitempty"`
	ApplicationStatus   string        `json:"application_status,omitempty"`
	ID                  string        `json:"id"`
	Name                string        `json:"name"`
	Description         string        `json:"description,omitempty"`
	Kind                EntryKind     `json:"kind"`
	SourceAgent         string        `json:"source_agent"`
	Sources             []string      `json:"sources,omitempty"`
	SourceRepo          string        `json:"source_repo,omitempty"`
	SourcePath          string        `json:"source_path"`
	InstalledPath       string        `json:"installed_path,omitempty"`
	Version             string        `json:"version,omitempty"`
	Scope               Scope         `json:"scope"`
	SupportedProviders  []string      `json:"supported_providers"`
	RequiredPermissions []string      `json:"required_permissions,omitempty"`
	Dependencies        []string      `json:"dependencies,omitempty"`
	AuthStatus          string        `json:"auth_status"`
	Health              string        `json:"health"`
	Compatibility       Compatibility `json:"compatibility"`
	Conflicts           []string      `json:"conflicts,omitempty"`
	Enabled             bool          `json:"enabled"`
	Imported            bool          `json:"imported"`
	Managed             bool          `json:"managed"`
	Transport           string        `json:"transport,omitempty"`
	LastUpdated         *time.Time    `json:"last_updated,omitempty"`
}

type ImportError struct {
	EntryID string `json:"entry_id"`
	Name    string `json:"name"`
	Error   string `json:"error"`
}

type ImportResult struct {
	Backup   BackupRecord    `json:"backup"`
	Imported []RegistryEntry `json:"imported"`
	Skipped  []string        `json:"skipped,omitempty"`
	Errors   []ImportError   `json:"errors,omitempty"`
}

type BackupRecord struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Path      string    `json:"path"`
	ItemCount int       `json:"item_count"`
	Note      string    `json:"note,omitempty"`
}

type ImportRequest struct {
	EntryIDs []string `json:"entry_ids"`
	Scope    Scope    `json:"scope,omitempty"`
	Note     string   `json:"note,omitempty"`
}

type ExportRequest struct {
	Targets []string `json:"targets"`
}

type ExportResult struct {
	TargetDir string   `json:"target_dir"`
	Files     []string `json:"files"`
}
