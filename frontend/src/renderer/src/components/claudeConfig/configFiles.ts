// Pure read/merge/write logic for the files Claude Code itself uses:
// settings.json, settings.local.json, CLAUDE.md and agents/*.md.
// Rule: unknown keys survive every edit; a file that fails to parse is never
// overwritten (callers get an error and must not write).

export type JSONObject = Record<string, unknown>

/** Minimal file access the panels need. Opus wires a real implementation (see index.ts). */
export interface ConfigFileBridge {
  /** Active CLAUDE_CONFIG_DIR, e.g. ~/.dicoding/acp/claude. */
  configDir(): Promise<string>
  /** Active project root (holds .claude/), or null when no project is open. */
  projectDir(): Promise<string | null>
  /** File text, or null when the file does not exist. */
  readText(path: string): Promise<string | null>
  writeText(path: string, content: string): Promise<void>
  /** Entry names (not paths) in a directory; [] when it does not exist. */
  listDir(path: string): Promise<string[]>
  removeFile(path: string): Promise<void>
}

export type SettingsScope = 'user' | 'project' | 'local'

export const SCOPE_LABEL: Record<SettingsScope, string> = {
  user: 'User',
  project: 'Project',
  local: 'Project (local)',
}

export function joinPath(...parts: string[]): string {
  return parts
    .map((p, i) => (i === 0 ? p.replace(/\/+$/, '') : p.replace(/^\/+|\/+$/g, '')))
    .filter((p, i) => i === 0 || p !== '')
    .join('/')
}

export function settingsPath(scope: SettingsScope, configDir: string, projectDir: string | null): string | null {
  if (scope === 'user') return joinPath(configDir, 'settings.json')
  if (!projectDir) return null
  return joinPath(projectDir, '.claude', scope === 'project' ? 'settings.json' : 'settings.local.json')
}

export function agentsDir(scope: 'user' | 'project', configDir: string, projectDir: string | null): string | null {
  if (scope === 'user') return joinPath(configDir, 'agents')
  return projectDir ? joinPath(projectDir, '.claude', 'agents') : null
}

// ---------- JSON ----------

export type ParseResult = { ok: true; value: JSONObject } | { ok: false; error: string }

export function parseSettings(text: string | null): ParseResult {
  if (text == null || text.trim() === '') return { ok: true, value: {} }
  try {
    const value: unknown = JSON.parse(text)
    if (value === null || typeof value !== 'object' || Array.isArray(value)) {
      return { ok: false, error: 'Top level must be a JSON object.' }
    }
    return { ok: true, value: value as JSONObject }
  } catch (err) {
    return { ok: false, error: err instanceof Error ? err.message : 'Invalid JSON.' }
  }
}

export function serializeSettings(value: JSONObject): string {
  return `${JSON.stringify(value, null, 2)}\n`
}

function asArray(v: unknown): unknown[] {
  return Array.isArray(v) ? v : []
}
function asObject(v: unknown): JSONObject {
  return v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as JSONObject) : {}
}

// ---------- hooks ----------

export const HOOK_EVENTS = [
  'PreToolUse',
  'PostToolUse',
  'UserPromptSubmit',
  'Notification',
  'Stop',
  'SubagentStop',
  'PreCompact',
  'SessionStart',
  'SessionEnd',
] as const

export interface HookEntry {
  event: string
  groupIndex: number
  hookIndex: number
  matcher: string
  type: string
  command: string
  timeout?: number
}

export function listHooks(settings: JSONObject): HookEntry[] {
  const out: HookEntry[] = []
  for (const [event, groups] of Object.entries(asObject(settings.hooks))) {
    asArray(groups).forEach((group, groupIndex) => {
      const g = asObject(group)
      asArray(g.hooks).forEach((hook, hookIndex) => {
        const h = asObject(hook)
        out.push({
          event,
          groupIndex,
          hookIndex,
          matcher: typeof g.matcher === 'string' ? g.matcher : '',
          type: typeof h.type === 'string' ? h.type : 'command',
          command: typeof h.command === 'string' ? h.command : '',
          timeout: typeof h.timeout === 'number' ? h.timeout : undefined,
        })
      })
    })
  }
  return out
}

export function addHook(
  settings: JSONObject,
  input: { event: string; matcher?: string; command: string; timeout?: number },
): JSONObject {
  const matcher = (input.matcher ?? '').trim()
  const hook: JSONObject = { type: 'command', command: input.command.trim() }
  if (input.timeout && input.timeout > 0) hook.timeout = input.timeout
  const hooks = { ...asObject(settings.hooks) }
  const groups = [...asArray(hooks[input.event])]
  const at = groups.findIndex((g) => {
    const m = asObject(g).matcher
    return (typeof m === 'string' ? m : '') === matcher
  })
  if (at >= 0) {
    const g = asObject(groups[at])
    groups[at] = { ...g, hooks: [...asArray(g.hooks), hook] }
  } else {
    groups.push(matcher ? { matcher, hooks: [hook] } : { hooks: [hook] })
  }
  hooks[input.event] = groups
  return { ...settings, hooks }
}

export function removeHook(
  settings: JSONObject,
  ref: { event: string; groupIndex: number; hookIndex: number },
): JSONObject {
  const hooks = { ...asObject(settings.hooks) }
  const groups = [...asArray(hooks[ref.event])]
  const g = asObject(groups[ref.groupIndex])
  const remaining = asArray(g.hooks).filter((_, i) => i !== ref.hookIndex)
  if (remaining.length === asArray(g.hooks).length) return settings
  if (remaining.length === 0) groups.splice(ref.groupIndex, 1)
  else groups[ref.groupIndex] = { ...g, hooks: remaining }
  if (groups.length === 0) delete hooks[ref.event]
  else hooks[ref.event] = groups
  const next = { ...settings }
  if (Object.keys(hooks).length === 0) delete next.hooks
  else next.hooks = hooks
  return next
}

// ---------- permissions ----------

export type RuleList = 'allow' | 'ask' | 'deny'
export const RULE_LISTS: RuleList[] = ['allow', 'ask', 'deny']
export const PERMISSION_MODES = ['default', 'acceptEdits', 'plan', 'bypassPermissions'] as const

const RULE_RE = /^[A-Za-z_][\w.:-]*(\(.+\))?$/

export function validateRule(rule: string): string | null {
  const r = rule.trim()
  if (!r) return 'Enter a rule.'
  if (!RULE_RE.test(r)) return 'Use Tool or Tool(pattern), e.g. Bash(npm run test:*).'
  return null
}

export function listRules(settings: JSONObject, list: RuleList): string[] {
  return asArray(asObject(settings.permissions)[list]).filter((r): r is string => typeof r === 'string')
}

export function addRule(settings: JSONObject, list: RuleList, rule: string): JSONObject {
  const r = rule.trim()
  const perms = { ...asObject(settings.permissions) }
  const current = asArray(perms[list])
  if (current.includes(r)) return settings
  perms[list] = [...current, r]
  return { ...settings, permissions: perms }
}

export function removeRule(settings: JSONObject, list: RuleList, rule: string): JSONObject {
  const perms = { ...asObject(settings.permissions) }
  const current = asArray(perms[list])
  if (!current.includes(rule)) return settings
  perms[list] = current.filter((r) => r !== rule)
  return { ...settings, permissions: perms }
}

export function moveRule(settings: JSONObject, from: RuleList, to: RuleList, rule: string): JSONObject {
  if (from === to) return settings
  return addRule(removeRule(settings, from, rule), to, rule)
}

export function setDefaultMode(settings: JSONObject, mode: string): JSONObject {
  const perms = { ...asObject(settings.permissions) }
  if (mode === 'default') delete perms.defaultMode
  else perms.defaultMode = mode
  return { ...settings, permissions: perms }
}

export function getDefaultMode(settings: JSONObject): string {
  const m = asObject(settings.permissions).defaultMode
  return typeof m === 'string' ? m : 'default'
}

// ---------- agents (markdown + frontmatter) ----------

export interface AgentDoc {
  name: string
  description: string
  tools: string
  model: string
  body: string
}

interface FrontmatterSplit {
  /** Raw lines between the --- fences; null when the file has none. */
  lines: string[] | null
  body: string
}

function splitFrontmatter(text: string): FrontmatterSplit {
  const m = /^---\r?\n([\s\S]*?)\r?\n---[ \t]*(?:\r?\n|$)([\s\S]*)$/.exec(text)
  if (!m) return { lines: null, body: text }
  return { lines: m[1].split(/\r?\n/), body: m[2] }
}

/** Groups raw lines into [key, lines[]] so multi-line values stay attached. */
function groupFrontmatter(lines: string[]): Array<{ key: string | null; lines: string[] }> {
  const groups: Array<{ key: string | null; lines: string[] }> = []
  for (const line of lines) {
    const m = /^([A-Za-z_][\w-]*):/.exec(line)
    if (m) groups.push({ key: m[1], lines: [line] })
    else if (groups.length > 0) groups[groups.length - 1].lines.push(line)
    else groups.push({ key: null, lines: [line] })
  }
  return groups
}

function unquote(v: string): string {
  const t = v.trim()
  if (t.length >= 2 && ((t[0] === '"' && t.at(-1) === '"') || (t[0] === "'" && t.at(-1) === "'"))) {
    return t.slice(1, -1).replace(/\\n/g, '\n').replace(/\\"/g, '"')
  }
  return t
}

function formatValue(v: string): string {
  if (v === '' || /[:#\n"']|^\s|\s$/.test(v)) return JSON.stringify(v)
  return v
}

export function parseAgent(text: string): AgentDoc {
  const { lines, body } = splitFrontmatter(text)
  const values: Record<string, string> = {}
  for (const g of groupFrontmatter(lines ?? [])) {
    if (g.key) values[g.key] = unquote(g.lines[0].slice(g.lines[0].indexOf(':') + 1))
  }
  return {
    name: values.name ?? '',
    description: values.description ?? '',
    tools: values.tools ?? '',
    model: values.model ?? '',
    body,
  }
}

const AGENT_KEYS: Array<keyof Omit<AgentDoc, 'body'>> = ['name', 'description', 'tools', 'model']

/** Writes the known keys back, keeping unknown frontmatter keys (color, etc.) in place. */
export function serializeAgent(doc: AgentDoc, original?: string): string {
  const groups = groupFrontmatter(splitFrontmatter(original ?? '').lines ?? [])
  const out: string[] = []
  const written = new Set<string>()
  for (const g of groups) {
    if (g.key && (AGENT_KEYS as string[]).includes(g.key)) {
      const v = doc[g.key as keyof AgentDoc]
      written.add(g.key)
      if (v !== '') out.push(`${g.key}: ${formatValue(v)}`)
    } else {
      out.push(...g.lines)
    }
  }
  for (const k of AGENT_KEYS) {
    if (!written.has(k) && doc[k] !== '') out.push(`${k}: ${formatValue(doc[k])}`)
  }
  return `---\n${out.join('\n')}\n---\n${doc.body.replace(/^\n+/, '')}`
}

export function agentFileName(name: string): string | null {
  const slug = name.trim().toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '')
  return slug ? `${slug}.md` : null
}

// ---------- memory (CLAUDE.md) ----------

export interface MemoryFileRef {
  id: string
  label: string
  path: string
}

export function memoryFiles(configDir: string, projectDir: string | null): MemoryFileRef[] {
  const files: MemoryFileRef[] = [{ id: 'user', label: 'User CLAUDE.md', path: joinPath(configDir, 'CLAUDE.md') }]
  if (projectDir) {
    files.push(
      { id: 'project', label: 'Project CLAUDE.md', path: joinPath(projectDir, 'CLAUDE.md') },
      { id: 'project-dot', label: '.claude/CLAUDE.md', path: joinPath(projectDir, '.claude', 'CLAUDE.md') },
      { id: 'local', label: 'CLAUDE.local.md', path: joinPath(projectDir, 'CLAUDE.local.md') },
    )
  }
  return files
}

/** Rough size estimate (about 4 characters per token); labelled "approx" in the UI. */
export function estimateTokens(text: string): number {
  return Math.ceil(text.length / 4)
}

/** Claude Code's `# note` shortcut: append a bullet, keeping existing text intact. */
export function appendMemoryNote(text: string, note: string): string {
  const line = `- ${note.trim().replace(/^#\s*/, '')}`
  if (text.trim() === '') return `${line}\n`
  return `${text.replace(/\s+$/, '')}\n${line}\n`
}

// ---------- context / cost ----------

export interface ContextUsageInput {
  contextTokens?: number
  contextWindowTokens?: number
}

export interface ContextBreakdown {
  used: number
  window: number | null
  percent: number | null
  memoryTokens: number
  otherTokens: number
}

export function contextBreakdown(usage: ContextUsageInput, memoryTokens: number): ContextBreakdown {
  const used = Math.max(0, usage.contextTokens ?? 0)
  const window = usage.contextWindowTokens && usage.contextWindowTokens > 0 ? usage.contextWindowTokens : null
  const mem = Math.min(memoryTokens, used)
  return {
    used,
    window,
    percent: window ? Math.min(100, Math.round((used / window) * 1000) / 10) : null,
    memoryTokens: mem,
    otherTokens: used - mem,
  }
}

/** INR formatting for the /cost panel (default currency in this app). */
export function formatInr(amount: number | null | undefined): string {
  if (amount == null) return 'n/a'
  if (amount > 0 && amount < 0.01) return '<₹0.01'
  return `₹${amount.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}
