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

export const FILE_CHANGED = 'The file changed since it was loaded. Reload and try again.'

function strictObject(v: unknown, what: string): JSONObject {
  if (v === undefined) return {}
  if (v !== null && typeof v === 'object' && !Array.isArray(v)) return v as JSONObject
  throw new Error(`"${what}" in this file is not an object, so it was not changed. Fix it by hand first.`)
}
function strictArray(v: unknown, what: string): unknown[] {
  if (v === undefined) return []
  if (Array.isArray(v)) return v
  throw new Error(`"${what}" in this file is not a list, so it was not changed. Fix it by hand first.`)
}

export function addHook(
  settings: JSONObject,
  input: { event: string; matcher?: string; command: string; timeout?: number },
): JSONObject {
  const matcher = (input.matcher ?? '').trim()
  const hook: JSONObject = { type: 'command', command: input.command.trim() }
  if (input.timeout && input.timeout > 0) hook.timeout = input.timeout
  const hooks = { ...strictObject(settings.hooks, 'hooks') }
  const groups = [...strictArray(hooks[input.event], `hooks.${input.event}`)]
  for (const g of groups) strictObject(g, `hooks.${input.event}[]`)
  const at = groups.findIndex((g) => {
    const m = (g as JSONObject).matcher
    return (typeof m === 'string' ? m : '') === matcher
  })
  if (at >= 0) {
    const g = groups[at] as JSONObject
    groups[at] = { ...g, hooks: [...strictArray(g.hooks, `hooks.${input.event}[].hooks`), hook] }
  } else {
    groups.push(matcher ? { matcher, hooks: [hook] } : { hooks: [hook] })
  }
  hooks[input.event] = groups
  return { ...settings, hooks }
}

/** Removes one hook after checking the entry at that position still matches `ref`. */
export function removeHook(settings: JSONObject, ref: HookEntry): JSONObject {
  const hooks = { ...asObject(settings.hooks) }
  const groups = [...asArray(hooks[ref.event])]
  const g = asObject(groups[ref.groupIndex])
  const existing = asArray(g.hooks)
  const target = asObject(existing[ref.hookIndex])
  const same =
    (typeof g.matcher === 'string' ? g.matcher : '') === ref.matcher &&
    (typeof target.type === 'string' ? target.type : 'command') === ref.type &&
    target.command === ref.command
  if (!same) throw new Error(FILE_CHANGED)
  const remaining = existing.filter((_, i) => i !== ref.hookIndex)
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
  const perms = { ...strictObject(settings.permissions, 'permissions') }
  const current = strictArray(perms[list], `permissions.${list}`)
  if (current.includes(r)) return settings
  perms[list] = [...current, r]
  return { ...settings, permissions: perms }
}

export function removeRule(settings: JSONObject, list: RuleList, rule: string): JSONObject {
  const perms = { ...asObject(settings.permissions) }
  const current = asArray(perms[list])
  if (!current.includes(rule)) throw new Error(FILE_CHANGED)
  perms[list] = current.filter((r) => r !== rule)
  return { ...settings, permissions: perms }
}

export function moveRule(settings: JSONObject, from: RuleList, to: RuleList, rule: string): JSONObject {
  if (from === to) return settings
  return addRule(removeRule(settings, from, rule), to, rule)
}

export function setDefaultMode(settings: JSONObject, mode: string): JSONObject {
  const perms = { ...strictObject(settings.permissions, 'permissions') }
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
  /** Keys whose YAML is a block scalar, list or multi-line value. Shown read-only; their lines are never rewritten. */
  locked?: string[]
}

type AgentKey = 'name' | 'description' | 'tools' | 'model'
const AGENT_KEYS: AgentKey[] = ['name', 'description', 'tools', 'model']

interface FrontmatterSplit {
  /** Raw lines between the --- fences; null when the file has none. */
  lines: string[] | null
  body: string
}

function splitFrontmatter(text: string): FrontmatterSplit {
  const m = /^---\r?\n(?:([\s\S]*?)\r?\n)?---[ \t]*(?:\r?\n|$)([\s\S]*)$/.exec(text)
  if (!m) return { lines: null, body: text }
  return { lines: m[1] ? m[1].split(/\r?\n/) : [], body: m[2] }
}

/** Groups raw lines into key blocks so multi-line values stay attached. */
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

function rawValue(line: string): string {
  return line.slice(line.indexOf(':') + 1)
}

function isComplex(g: { lines: string[] }): boolean {
  if (g.lines.length > 1 && g.lines.slice(1).some((l) => l.trim() !== '')) return true
  const v = rawValue(g.lines[0]).trim()
  return /^[|>]/.test(v) || /^[[{]/.test(v)
}

const SIMPLE_ESCAPES: Record<string, string> = {
  n: '\n', t: '\t', r: '\r', '0': '\0', '"': '"', '\\': '\\', '/': '/', ' ': ' ', b: '\b', f: '\f', e: '\x1b',
}

function decodeDouble(inner: string): string {
  let out = ''
  for (let i = 0; i < inner.length; i++) {
    const c = inner[i]
    if (c !== '\\') { out += c; continue }
    const n = inner[++i]
    if (n === 'u' || n === 'x' || n === 'U') {
      const len = n === 'x' ? 2 : n === 'u' ? 4 : 8
      const hex = inner.slice(i + 1, i + 1 + len)
      if (hex.length === len && /^[0-9a-fA-F]+$/.test(hex)) {
        out += String.fromCodePoint(parseInt(hex, 16))
        i += len
        continue
      }
    }
    out += n !== undefined && n in SIMPLE_ESCAPES ? SIMPLE_ESCAPES[n] : `\\${n ?? ''}`
  }
  return out
}

export function decodeScalar(v: string): string {
  const t = v.trim()
  if (t.length >= 2 && t[0] === '"' && t.at(-1) === '"') return decodeDouble(t.slice(1, -1))
  if (t.length >= 2 && t[0] === "'" && t.at(-1) === "'") return t.slice(1, -1).replace(/''/g, "'")
  return t.replace(/\s+#.*$/, '')
}

const RESERVED = /^(true|false|null|yes|no|on|off|y|n|~)$/i
const NUMERIC = /^[-+]?(\.\d+|\d[\d_]*(\.\d*)?)([eE][-+]?\d+)?$|^0x[0-9a-f]+$|^0o[0-7]+$|^[-+]?\.(inf|nan)$/i

export function encodeScalar(v: string): string {
  const needsQuote =
    v === '' ||
    /^[[\]{}*&!%@`|>\-?:#,']/.test(v) ||
    // eslint-disable-next-line no-control-regex -- control characters are what must be quoted
    /[:#]|[\u0000-\u001f\u007f"\\]/.test(v) ||
    /^\s|\s$/.test(v) ||
    RESERVED.test(v) ||
    NUMERIC.test(v)
  // JSON string syntax is valid YAML double-quoted syntax.
  return needsQuote ? JSON.stringify(v) : v
}

export function parseAgent(text: string): AgentDoc {
  const { lines, body } = splitFrontmatter(text)
  const values: Record<string, string> = {}
  const locked: string[] = []
  for (const g of groupFrontmatter(lines ?? [])) {
    if (!g.key || !(AGENT_KEYS as string[]).includes(g.key)) continue
    if (isComplex(g)) {
      locked.push(g.key)
      values[g.key] = g.lines.map((l, i) => (i === 0 ? rawValue(l) : l)).map((l) => l.trim()).filter(Boolean).join(' ')
    } else {
      values[g.key] = decodeScalar(rawValue(g.lines[0]))
    }
  }
  return {
    name: values.name ?? '',
    description: values.description ?? '',
    tools: values.tools ?? '',
    model: values.model ?? '',
    body,
    locked,
  }
}

/**
 * Writes an agent back. A key's original lines are kept byte for byte unless
 * the user changed that value; locked (block/list) keys are never rewritten;
 * unknown keys and the body are kept as they were.
 */
export function serializeAgent(doc: AgentDoc, original?: string): string {
  const orig = original ?? ''
  const eol = orig.includes('\r\n') ? '\r\n' : '\n'
  const origSplit = splitFrontmatter(orig)
  const origDoc = parseAgent(orig)
  const locked = origDoc.locked ?? []
  const out: string[] = []
  const seen = new Set<string>()
  for (const g of groupFrontmatter(origSplit.lines ?? [])) {
    const key = g.key as AgentKey | null
    if (!key || !AGENT_KEYS.includes(key)) {
      out.push(...g.lines)
      continue
    }
    seen.add(key)
    if (locked.includes(key) || doc[key] === origDoc[key]) out.push(...g.lines)
    else if (doc[key] !== '') out.push(`${key}: ${encodeScalar(doc[key])}`)
  }
  for (const k of AGENT_KEYS) {
    if (!seen.has(k) && doc[k] !== '') out.push(`${k}: ${encodeScalar(doc[k])}`)
  }
  const body = original !== undefined && doc.body === origDoc.body ? origSplit.body : doc.body.replace(/^\n+/, '')
  return `---${eol}${out.join(eol)}${eol}---${eol}${body}`
}

export function agentSlug(name: string): string {
  return name.trim().toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '')
}

export function agentFileName(name: string): string | null {
  const slug = agentSlug(name)
  return slug ? `${slug}.md` : null
}

/** Creates a new agent file. The slug becomes both the file name and the frontmatter `name`. Never overwrites. */
export async function createAgent(
  bridge: Pick<ConfigFileBridge, 'readText' | 'writeText'>,
  dir: string,
  doc: AgentDoc,
): Promise<{ error: string } | { file: string }> {
  const slug = agentSlug(doc.name)
  if (!slug) return { error: 'Give the agent a name (letters, numbers, hyphens).' }
  if (!doc.description.trim()) return { error: 'A description tells Claude when to use this agent.' }
  const file = `${slug}.md`
  const path = joinPath(dir, file)
  if ((await bridge.readText(path)) !== null) return { error: `An agent named "${slug}" already exists.` }
  await bridge.writeText(path, serializeAgent({ ...doc, name: slug, locked: undefined }))
  return { file }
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

/** True when the file on disk no longer matches what the editor loaded. */
export function memoryConflict(base: string, disk: string | null): boolean {
  return (disk ?? '') !== base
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
  if (amount == null || !Number.isFinite(amount)) return 'n/a'
  const sign = amount < 0 ? '-' : ''
  const abs = Math.abs(amount)
  if (abs > 0 && abs < 0.005) return `${sign}<₹0.01`
  return `${sign}₹${abs.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}
