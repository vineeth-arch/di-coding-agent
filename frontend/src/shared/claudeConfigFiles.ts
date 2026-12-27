export const CLAUDE_CONFIG_FILES_CHANNEL = 'jaz:claude-config-files'

// Renderer access to Claude Code's own config files, nothing else: the active
// CLAUDE_CONFIG_DIR tree, any `.claude/` directory, and CLAUDE.md /
// CLAUDE.local.md files. Main enforces this with isClaudeConfigPath.
export type ClaudeConfigFilesAPI = {
  configDir: () => Promise<string>
  readText: (path: string) => Promise<string | null>
  writeText: (path: string, content: string) => Promise<void>
  listDir: (path: string) => Promise<string[]>
  removeFile: (path: string) => Promise<void>
}

const MEMORY_FILES = new Set(['CLAUDE.md', 'CLAUDE.local.md'])

// isClaudeConfigPath reports whether an absolute, already-resolved path is a
// Claude config file the renderer may touch. Pure so it is unit-testable.
export function isClaudeConfigPath(path: string, configDir: string): boolean {
  if (!path.startsWith('/') || path.split('/').includes('..')) return false
  const dir = configDir.replace(/\/+$/, '')
  if (path === dir || path.startsWith(dir + '/')) return true
  const parts = path.split('/')
  const name = parts[parts.length - 1] ?? ''
  if (MEMORY_FILES.has(name)) return true
  return parts.slice(0, -1).includes('.claude') || name === '.claude'
}
