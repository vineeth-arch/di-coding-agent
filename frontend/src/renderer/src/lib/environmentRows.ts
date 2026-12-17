export type EnvironmentContextFile = { path: string; source: 'project' | 'user' | 'memory' }

export type EnvironmentRow =
  | { kind: 'folder'; key: string; label: string; title: string }
  | { kind: 'branch'; key: 'branch'; label: string }
  | { kind: 'instructions'; key: 'instructions'; label: 'Instructions'; hint: string; title?: string }
  | { kind: 'memory'; key: 'memory'; label: 'Memory'; hint: string; title: string }

export type EnvironmentInput = {
  cloud?: boolean
  cwd?: string
  additionalDirectories?: { cwd: string }[]
  // Empty or undefined when the working folder is not a git checkout.
  branch?: string
  contextFiles?: EnvironmentContextFile[]
  servers?: { status: string }[]
  outputs?: { id: string; label: string }[]
  changes?: { added: number; deleted: number }[]
  maxOutputs?: number
}

export type EnvironmentModel = {
  rows: EnvironmentRow[]
  connectors: { reconnect: number; summary: string } | null
  outputs: { items: { id: string; label: string }[]; more: number }
  changes: { added: number; deleted: number } | null
}

export function basename(path: string) {
  const parts = path.split(/[\\/]/).filter(Boolean)
  return parts[parts.length - 1] ?? path
}

const INSTRUCTION_FILE = /^(claude|agents)\.md$/i

export function environmentRows(input: EnvironmentInput): EnvironmentModel {
  const { cloud = false, cwd, branch, maxOutputs = 6 } = input
  const rows: EnvironmentRow[] = []
  const files = input.contextFiles ?? []
  if (!cloud) {
    if (cwd) rows.push({ kind: 'folder', key: `folder:${cwd}`, label: basename(cwd), title: cwd })
    for (const dir of input.additionalDirectories ?? []) {
      if (dir.cwd) rows.push({ kind: 'folder', key: `folder:${dir.cwd}`, label: basename(dir.cwd), title: dir.cwd })
    }
    if (cwd && branch) rows.push({ kind: 'branch', key: 'branch', label: branch })
    const instructions = files.find((file) => file.source === 'project' && INSTRUCTION_FILE.test(basename(file.path)))
    if (cwd) {
      rows.push({
        kind: 'instructions',
        key: 'instructions',
        label: 'Instructions',
        hint: instructions ? basename(instructions.path) : 'None',
        title: instructions?.path,
      })
    }
  }
  const memory = files.find((file) => file.source === 'memory')
  if (memory) rows.push({ kind: 'memory', key: 'memory', label: 'Memory', hint: basename(memory.path), title: memory.path })

  const servers = input.servers
  const reconnect = servers?.filter((server) => server.status === 'needs_auth' || server.status === 'auth_error').length ?? 0
  const connectors = servers ? { reconnect, summary: reconnect > 0 ? `${reconnect} to reconnect` : 'All connected' } : null

  const outputs = input.outputs ?? []
  const shown = outputs.slice(0, maxOutputs)

  let changes: EnvironmentModel['changes'] = null
  if (!cloud && cwd && branch && input.changes) {
    const added = input.changes.reduce((sum, file) => sum + file.added, 0)
    const deleted = input.changes.reduce((sum, file) => sum + file.deleted, 0)
    if (added > 0 || deleted > 0) changes = { added, deleted }
  }
  return { rows, connectors, outputs: { items: shown, more: outputs.length - shown.length }, changes }
}
