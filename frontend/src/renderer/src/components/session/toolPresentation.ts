import { mcpLabel } from '@/lib/mcpApps'
import type { ACPToolCall, ACPToolContent, MCPInvocation } from '@/lib/api/types'
import { normalized } from './TranscriptUtils'

export type DisplayToolCall = Omit<ACPToolCall, 'raw_input'> & { raw_input?: unknown }

export type ToolCategory =
  | 'agent'
  | 'web_search'
  | 'web_fetch'
  | 'edit'
  | 'read'
  | 'search'
  | 'image'
  | 'mcp'
  | 'command'
  | 'tool'

export interface WebResult {
  url: string
  title: string
}

export type ToolPreview =
  | { type: 'web_results'; total: number; items: WebResult[] }
  | { type: 'web_fetch'; item: WebResult }

export interface ToolPresentation {
  category: ToolCategory
  mcp?: MCPInvocation
  label: string
  meta: string
  output?: unknown
  command?: string
  description?: string
  preview?: ToolPreview
}

export function isRunningToolStatus(status?: string): boolean {
  return ['pending', 'in_progress', 'in-progress', 'running'].includes(normalized(status))
}

const toolNames: Record<string, { category?: ToolCategory; label: string }> = {
  agent: { label: 'Agent' },
  applypatch: { category: 'edit', label: 'Edit file' },
  bash: { category: 'command', label: 'Bash' },
  edit: { category: 'edit', label: 'Edit' },
  execcommand: { category: 'command', label: 'Command' },
  glob: { category: 'search', label: 'Glob' },
  grep: { category: 'search', label: 'Grep' },
  ls: { category: 'read', label: 'List files' },
  multiedit: { category: 'edit', label: 'Edit' },
  notebookedit: { category: 'edit', label: 'Edit notebook' },
  notebookread: { category: 'read', label: 'Read notebook' },
  read: { category: 'read', label: 'Read' },
  readmcpresource: { category: 'read', label: 'Read resource' },
  task: { label: 'Task' },
  toolsearch: { category: 'search', label: 'Find tool' },
  todowrite: { label: 'Update plan' },
  updateplan: { label: 'Update plan' },
  viewimage: { category: 'image', label: 'View image' },
  webfetch: { category: 'web_fetch', label: 'Web fetch' },
  websearch: { category: 'web_search', label: 'Web search' },
  write: { category: 'edit', label: 'Write' },
  writestdin: { category: 'command', label: 'Terminal input' },
}

const kindCategories: Record<string, ToolCategory> = {
  delete: 'edit',
  edit: 'edit',
  execute: 'command',
  fetch: 'web_fetch',
  move: 'edit',
  read: 'read',
  search: 'search',
}

const categoryPhrases: Record<ToolCategory, (count: number) => string> = {
  agent: (count) => `worked with ${count === 1 ? 'an agent' : 'agents'}`,
  web_search: () => 'searched the web',
  web_fetch: (count) => `visited ${count === 1 ? 'a page' : 'pages'}`,
  edit: (count) => `edited ${count === 1 ? 'a file' : 'files'}`,
  read: (count) => `read ${count === 1 ? 'a file' : 'files'}`,
  search: (count) => `searched ${count === 1 ? 'once' : 'files'}`,
  image: (count) => `viewed ${count === 1 ? 'an image' : 'images'}`,
  mcp: (count) => `used ${count} plugin tools`,
  command: (count) => `ran ${count === 1 ? 'a command' : 'commands'}`,
  tool: (count) => `used ${count === 1 ? 'a tool' : 'tools'}`,
}

export function toolNameKey(name?: string): string {
  return (name ?? '').toLowerCase().replace(/[\s_-]/g, '')
}

export function toolNameLabel(name?: string): string {
  return toolNames[toolNameKey(name)]?.label ?? name ?? ''
}

export function mcpInvocation(call: DisplayToolCall): MCPInvocation | undefined {
  if (call.mcp) return call.mcp
  const input = objectValue(call.raw_input)
  if (typeof input?.server !== 'string' || typeof input.tool !== 'string' || !('arguments' in input)) return
  if (input.server !== 'jaz_mcp' && call.title !== `${input.server}: ${input.tool}`) return
  const legacy = input.server === 'jaz_mcp' && /^mcp_(.+?)_main_(.+)$/.exec(input.tool)
  if (legacy) return { server_id: legacy[1], tool: legacy[2], plugin_id: legacy[1] }
  return { server_id: input.server, tool: input.tool }
}

export function toolCallCategory(call: DisplayToolCall): ToolCategory {
  return mcpInvocation(call) ? 'mcp' : nativeCategory(call)
}

function nativeCategory(call: DisplayToolCall): ToolCategory {
  if (agentToolLabel(call)) return 'agent'
  const category =
    toolNames[toolNameKey(call.tool_name)]?.category || kindCategories[(call.kind ?? '').toLowerCase()]
  if (category) return category
  const title = call.title ?? call.id
  if (/^edit\s/i.test(title)) return 'edit'
  if (/^read\s/i.test(title)) return 'read'
  if (/^search\s/i.test(title)) return 'search'
  if (/^view image\s/i.test(title)) return 'image'
  if (/^(command\s+-v|npx\s|npm\s|bun\s|go\s|git\s|python3?\s|tidy\s|wc\s|rg\s)/i.test(title)) return 'command'
  return 'tool'
}

function objectValue(value: unknown): Record<string, unknown> | undefined {
  if (typeof value === 'string') {
    try {
      value = JSON.parse(value)
    } catch {
      return undefined
    }
  }
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined
}

function readField(value: unknown, key: string): string {
  const field = objectValue(value)?.[key]
  return typeof field === 'string' ? field.trim() : ''
}

const agentActions: Record<string, { active: string; completed: string; verb: string }> = {
  spawnAgent: { active: 'Creating', completed: 'Created', verb: 'create' },
  sendInput: { active: 'Messaging', completed: 'Messaged', verb: 'message' },
  resumeAgent: { active: 'Resuming', completed: 'Resumed', verb: 'resume' },
  wait: { active: 'Waiting for', completed: 'Waited for', verb: 'wait for' },
  closeAgent: { active: 'Closing', completed: 'Closed', verb: 'close' },
  started: { active: 'Creating', completed: 'Created', verb: 'create' },
  interacted: { active: 'Interacting with', completed: 'Interacted with', verb: 'interact with' },
  interrupted: { active: 'Interrupting', completed: 'Interrupted', verb: 'interrupt' },
}

function agentToolLabel(call: DisplayToolCall): string | undefined {
  const input = objectValue(call.raw_input) ?? {}
  const activity = typeof input.agentThreadId === 'string' && typeof input.activityKind === 'string'
    ? input.activityKind
    : undefined
  const receivers = Array.isArray(input.receiverThreadIds) ? input.receiverThreadIds : undefined
  const collaboration = typeof input.senderThreadId === 'string' && receivers
  const name = call.tool_name?.startsWith('codex.')
    ? call.tool_name.slice('codex.'.length)
    : activity ?? (collaboration ? call.title ?? '' : '')
  if (name === 'completed') return normalized(call.status) === 'failed' ? 'Agent failed' : 'Agent finished'
  if (!Object.hasOwn(agentActions, name)) return undefined
  const action = agentActions[name]
  const count = collaboration ? receivers.length : 1
  const target = count > 1 ? `${count} agents` : 'an agent'
  if (normalized(call.status) === 'failed') return `Failed to ${action.verb} ${target}`
  return `${isRunningToolStatus(call.status) ? action.active : action.completed} ${target}`
}

function cleanTitle(title?: string): string {
  return (title ?? '').trim().replace(/^"+|"+$/g, '').replace(/:\s*$/, '')
}

export function toolDomain(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, '')
  } catch {
    return ''
  }
}

function parseResultText(text: string): WebResult | undefined {
  const trimmed = text.trim()
  const paren = trimmed.match(/^(.*?)\s*\((https?:\/\/\S+)\)\s*$/)
  if (paren) return { title: paren[1].trim() || toolDomain(paren[2]), url: paren[2] }
  const url = trimmed.match(/https?:\/\/[^\s)]+/)?.[0]
  if (!url) return undefined
  const title = trimmed.replace(url, '').replace(/[()]/g, '').trim()
  return { title: title || toolDomain(url), url }
}

function webResults(content?: ACPToolContent[]): WebResult[] {
  const results: WebResult[] = []
  const seen = new Set<string>()
  for (const block of content ?? []) {
    const result =
      block.type === 'link' && block.uri
        ? { url: block.uri, title: block.title || toolDomain(block.uri) }
        : block.type === 'text' && block.text
          ? parseResultText(block.text)
          : undefined
    if (!result || seen.has(result.url)) continue
    seen.add(result.url)
    results.push(result)
  }
  return results
}

function searchQuery(call: DisplayToolCall): string {
  const title = cleanTitle(call.title)
  return (
    readField(call.raw_input, 'query') ||
    (/^(web|x) search$/i.test(title) ? '' : title.replace(/^(web|x) search:\s*/i, ''))
  )
}

function fetchURL(call: DisplayToolCall): string {
  const inputURL = readField(call.raw_input, 'url')
  if (inputURL) return inputURL
  const titleURL = (call.title ?? '').match(/https?:\/\/\S+/)?.[0]
  if (titleURL) return titleURL
  for (const block of call.content ?? []) {
    if (block.type === 'link' && block.uri) return block.uri
    const textURL = block.text?.match(/https?:\/\/\S+/)?.[0]
    if (textURL) return textURL
  }
  return ''
}

function previewText(content?: ACPToolContent[]): string {
  const parts: string[] = []
  for (const block of content ?? []) {
    if (block.type === 'text' && block.text) parts.push(block.text)
    else if (block.type === 'link' && block.uri)
      parts.push(block.title ? `${block.title} — ${block.uri}` : block.uri)
    else if (block.type === 'diff')
      parts.push(`${block.path ? `# ${block.path}\n` : ''}${block.new_text ?? ''}`)
  }
  return parts.join('\n\n').trim()
}

function rawOutput(call: DisplayToolCall): unknown {
  return call.raw_output ?? (call.runtime?.terminal_output || previewText(call.content) || undefined)
}

function inputHint(call: DisplayToolCall): string {
  for (const key of ['file_path', 'path', 'target_file', 'target_directory', 'pattern', 'query', 'url']) {
    const value = readField(call.raw_input, key)
    if (value) return value
  }
  return ''
}

function commandText(call: DisplayToolCall): string {
  const input = objectValue(call.raw_input)
  for (const key of ['command', 'cmd', 'script']) {
    const value = input?.[key]
    if (typeof value === 'string' && value.trim()) return value.trim()
    if (Array.isArray(value) && value.length) return value.map(String).join(' ')
  }
  return ''
}

function callLabel(call: DisplayToolCall, category: ToolCategory, command: string, description: string): string {
  const agentLabel = agentToolLabel(call)
  if (agentLabel) return agentLabel
  if (category === 'web_search') return searchQuery(call) || 'Web search'
  if (category === 'web_fetch') {
    const url = fetchURL(call)
    return toolDomain(url) || url || call.title || 'Web fetch'
  }
  if (category === 'command') {
    return description || command || cleanTitle(call.title) || toolNameLabel(call.tool_name) || 'Command'
  }
  const title = cleanTitle(call.title)
  const hint = inputHint(call)
  if (title && hint && !title.includes(hint)) return `${title} · ${hint}`
  return title || hint || toolNameLabel(call.tool_name) || 'Tool'
}

function callMeta(call: DisplayToolCall, category: ToolCategory, totalResults: number): string {
  if (normalized(call.status) === 'failed') return category === 'agent' ? '' : 'failed'
  if (totalResults) return `${totalResults} result${totalResults === 1 ? '' : 's'}`
  const elapsed = call.runtime?.elapsed_time_seconds
  if (elapsed !== undefined) return `${elapsed < 10 ? elapsed.toFixed(1) : Math.round(elapsed)}s`
  if (isRunningToolStatus(call.status)) return ''
  const status = normalized(call.status)
  return status && !['completed', 'complete', 'done'].includes(status) ? call.status ?? '' : ''
}

export function toolCallPresentation(call: DisplayToolCall): ToolPresentation {
  const mcp = mcpInvocation(call)
  const category = mcp ? 'mcp' : nativeCategory(call)
  const command = category === 'command' ? commandText(call) : ''
  const description = readField(call.raw_input, 'description')
  const results = category === 'web_search' ? webResults(call.content) : []
  const fetch = category === 'web_fetch' ? fetchURL(call) : ''
  return {
    category,
    mcp,
    label: mcp ? mcpLabel(mcp) : callLabel(call, category, command, description),
    meta: callMeta(call, category, results.length),
    output: rawOutput(call),
    command: command || undefined,
    description: description || undefined,
    preview: results.length
      ? { type: 'web_results', total: results.length, items: results.slice(0, 3) }
      : fetch && normalized(call.status) !== 'failed'
        ? { type: 'web_fetch', item: { url: fetch, title: toolDomain(fetch) || fetch } }
        : undefined,
  }
}

function hasValue(value: unknown): boolean {
  if (value === undefined || value === null) return false
  if (typeof value === 'string') return value.trim() !== ''
  if (Array.isArray(value)) return value.length > 0
  if (typeof value === 'object') return Object.keys(value).length > 0
  return true
}

// Legacy grouped-run check (ActivityBlock): any header-worthy field counts.
export function hasToolCallDetail(call: DisplayToolCall): boolean {
  return Boolean(
    call.mcp ||
      call.title ||
      call.tool_name ||
      call.status ||
      call.raw_input !== undefined ||
      rawOutput(call) !== undefined,
  )
}

// Transcript rows expand only when expanding reveals something: input,
// non-empty output, or an inline diff. A title or status is already on the row.
export function hasExpandableToolDetail(call: DisplayToolCall): boolean {
  return (
    hasValue(call.raw_input) ||
    (call.content ?? []).some((block) => block.type === 'diff' && (block.old_text ?? '') !== (block.new_text ?? '')) ||
    hasValue(rawOutput(call))
  )
}

export function toolRunLabel(calls: DisplayToolCall[]): string {
  const counts = new Map<ToolCategory, number>()
  let failed = 0
  for (const call of calls) {
    const category = toolCallCategory(call)
    counts.set(category, (counts.get(category) ?? 0) + 1)
    if (normalized(call.status) === 'failed') failed += 1
  }
  const plugin = calls[0]?.mcp?.plugin_name
  if (plugin && counts.size === 1) return `${plugin} · ${calls.length} calls${failed ? `, ${failed} failed` : ''}`
  const label = [...counts]
    .map(([category, count]) => categoryPhrases[category](count))
    .join(', ')
  const sentence = label.slice(0, 1).toUpperCase() + label.slice(1)
  return failed ? `${sentence}, ${failed} failed` : sentence
}

// ---- Claude Code style transcript rows ------------------------------------

// 32951 -> "32.9k". Truncates (never rounds up) so the label matches what
// Claude Code prints for the same counts.
export function compactTokens(value: number): string {
  if (value < 1_000) return String(Math.max(0, Math.round(value)))
  const [unit, suffix] = value < 1_000_000 ? [1_000, 'k'] : [1_000_000, 'M']
  const scaled = Math.floor((value / unit) * 10) / 10
  return `${scaled.toFixed(1).replace(/\.0$/, '')}${suffix}`
}

export function compactionLabel(compaction?: { pre_tokens?: number; post_tokens?: number }): string {
  const pre = compaction?.pre_tokens
  const post = compaction?.post_tokens
  if (!pre) return 'Conversation compacted'
  if (post === undefined) return `Conversation compacted · ${compactTokens(pre)} tokens`
  return `Conversation compacted · ${compactTokens(pre)} → ${compactTokens(post)} tokens`
}

export function compactionOf(call?: Pick<DisplayToolCall, 'compaction'>) {
  return call?.compaction
}

export function stripAnsi(text: string): string {
  /* eslint-disable no-control-regex */
  return text
    // DCS / SOS / PM / APC strings (ESC P, X, ^, _ or 8-bit forms): drop the payload up to ST, or to the end if unterminated.
    .replace(/(?:\u001b[PX^_]|[\u0090\u0098\u009e\u009f])[\s\S]*?(?:\u001b\\|\u009c|$)/g, '')
    // OSC strings end at BEL or ST; an unterminated one runs to the end of its line.
    .replace(/(?:\u001b\]|\u009d)[^\u0007\u001b\u009c\n]*(?:\u0007|\u001b\\|\u009c)?/g, '')
    // CSI, 7-bit and 8-bit.
    .replace(/(?:\u001b\[|\u009b)[0-?]*[ -/]*[@-~]/g, '')
    // Remaining two-byte escapes.
    .replace(/\u001b[@-Z\\-_]/g, '')
    /* eslint-enable no-control-regex */
    // A carriage return rewrites the line: keep only what is visible last.
    .replace(/\r\n/g, '\n')
    .split('\n')
    .map((line) => (line.includes('\r') ? line.split('\r').filter(Boolean).pop() ?? '' : line))
    .join('\n')
}

export function durationLabel(seconds?: number): string {
  if (seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return ''
  if (seconds < 10 && seconds.toFixed(1) !== '10.0') return `${seconds.toFixed(1)}s`
  if (seconds < 59.5) return `${Math.round(seconds)}s`
  const total = Math.round(seconds)
  return `${Math.floor(total / 60)}m ${total % 60}s`
}

export function isBackgroundCall(call: DisplayToolCall): boolean {
  return call.runtime?.background === true
}

export function backgroundLabel(call: DisplayToolCall): string {
  if (!isBackgroundCall(call)) return ''
  const status = normalized(call.status)
  if (isRunningToolStatus(call.status)) return 'running in background'
  return status === 'failed' ? 'background task failed' : 'ran in background'
}

const rowVerbs: Record<ToolCategory, [string, string]> = {
  agent: ['Running agent', 'Ran agent'],
  web_search: ['Searching the web', 'Searched the web'],
  web_fetch: ['Fetching', 'Fetched'],
  edit: ['Editing', 'Edited'],
  read: ['Reading', 'Read'],
  search: ['Searching', 'Searched'],
  image: ['Viewing', 'Viewed'],
  mcp: ['Calling', 'Called'],
  command: ['Running', 'Ran'],
  tool: ['Using', 'Used'],
}

export type ToolRowStatus = 'running' | 'failed' | 'done'

export interface ToolRowSummary {
  verb: string
  target: string
  status: ToolRowStatus
  duration: string
  background: string
  result: string
}

function firstLine(value: unknown): string {
  const text = typeof value === 'string' ? value : value === undefined ? '' : safeJson(value)
  const line = stripAnsi(text.slice(0, 2048)).split('\n').map((part) => part.trim()).find(Boolean) ?? ''
  return line.length > 120 ? `${line.slice(0, 119)}…` : line
}

function safeJson(value: unknown): string {
  try {
    return JSON.stringify(value) ?? ''
  } catch {
    return ''
  }
}

// One row of the transcript: verb + target, status dot, duration, one-line
// result. Expansion shows the full detail elsewhere.
export function toolRowSummary(call: DisplayToolCall): ToolRowSummary {
  const presentation = toolCallPresentation(call)
  const status: ToolRowStatus = normalized(call.status) === 'failed' ? 'failed' : isRunningToolStatus(call.status) ? 'running' : 'done'
  const [active, past] = rowVerbs[presentation.category]
  const target = presentation.command ?? presentation.description ?? presentation.label
  return {
    verb: status === 'running' ? active : past,
    target,
    status,
    duration: durationLabel(call.runtime?.elapsed_time_seconds),
    background: backgroundLabel(call),
    result: status === 'running' ? '' : firstLine(presentation.output),
  }
}

export interface BackgroundTask {
  id: string
  label: string
  status: ToolRowStatus
  outputTail: string
}

export function backgroundTasks(calls: DisplayToolCall[], tailLines = 3): BackgroundTask[] {
  return calls.filter(isBackgroundCall).map((call) => {
    const presentation = toolCallPresentation(call)
    const output = presentation.output
    const text = stripAnsi(typeof output === 'string' ? output.slice(-4096) : '')
    return {
      id: call.id,
      label: presentation.command ?? presentation.label,
      status: normalized(call.status) === 'failed' ? 'failed' : isRunningToolStatus(call.status) ? 'running' : 'done',
      outputTail: text.split('\n').filter((line) => line.trim()).slice(-tailLines).join('\n'),
    }
  })
}

export function contextPercent(contextTokens?: number, window?: number | null): number | null {
  if (!contextTokens || !Number.isFinite(contextTokens) || !window || window <= 0) return null
  return Math.max(0, Math.min(100, Math.round((contextTokens / window) * 100)))
}

export function modeLabel(modeId?: string): string {
  if (!modeId) return ''
  const spaced = modeId.replace(/([a-z])([A-Z])/g, '$1 $2').replace(/[_-]+/g, ' ').trim()
  return spaced.charAt(0).toUpperCase() + spaced.slice(1)
}

// Lane B puts `verboseTranscript` on the session view state; read it
// defensively so this works before and after that lands.
export function isVerboseTranscript(viewState: unknown): boolean {
  return (viewState as { verboseTranscript?: unknown } | null | undefined)?.verboseTranscript === true
}
