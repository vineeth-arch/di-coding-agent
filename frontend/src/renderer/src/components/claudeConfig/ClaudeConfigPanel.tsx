import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Modal } from '@/components/ui/Modal'
import { MCPToolsModal } from '@/components/settings/MCPToolsModal'
import { mcpServersQuery } from '@/lib/api/mcp'
import { mcpStatusText } from '@/components/settings/MCPSettingsFormatting'
import { AgentsPanel } from './AgentsPanel'
import type { ConfigFileBridge } from './configFiles'
import { MemoryPanel } from './MemoryPanel'
import { closeClaudeConfigPanel, type ClaudeConfigPanelName, useClaudeConfigBridge, useOpenClaudeConfigPanel } from './panelStore'
import { HooksPanel, PermissionsPanel } from './SettingsPanels'
import { Notice, Row } from './shared'
import { ContextPanel, CostPanel, type ThreadContextUsage } from './UsagePanels'

const TITLES: Record<ClaudeConfigPanelName, { title: string; description: string }> = {
  hooks: { title: 'Hooks', description: 'Commands Claude Code runs around tool calls and session events.' },
  permissions: { title: 'Permissions', description: 'Allow, ask and deny rules for tools.' },
  agents: { title: 'Agents', description: 'Subagents stored as markdown files.' },
  memory: { title: 'Memory', description: 'CLAUDE.md files Claude reads at the start of every session.' },
  context: { title: 'Context', description: 'How much of the context window this thread is using.' },
  cost: { title: 'Cost', description: 'Spend and token use, in rupees.' },
  mcp: { title: 'MCP servers', description: 'Connected servers and their tools.' },
}

function McpPanel() {
  const servers = useQuery(mcpServersQuery)
  const [id, setId] = useState<string | null>(null)
  const list = servers.data?.servers ?? []
  const selected = list.find((s) => s.id === id) ?? null
  if (servers.isError) return <Notice tone="danger">Could not load MCP servers.</Notice>
  if (list.length === 0) return <Notice>{servers.isLoading ? 'Loading…' : 'No MCP servers configured.'}</Notice>
  return (
    <>
      <ul className="rounded-card bg-surface">
        {list.map((s) => (
          <Row key={s.id}>
            <button type="button" className="min-w-0 grow cursor-pointer text-left" onClick={() => setId(s.id)}>
              <p className="truncate text-[13px] font-medium text-ink">{s.name}</p>
              <p className="truncate text-[12px] text-ink-3">{mcpStatusText(s)}</p>
            </button>
          </Row>
        ))}
      </ul>
      <MCPToolsModal server={selected} onClose={() => setId(null)} />
    </>
  )
}

function Body({ name, bridge, usage }: { name: ClaudeConfigPanelName; bridge: ConfigFileBridge | null; usage?: ThreadContextUsage }) {
  const [paths, setPaths] = useState<{ configDir: string; projectDir: string | null } | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!bridge) return
    let live = true
    Promise.all([bridge.configDir(), bridge.projectDir()]).then(
      ([configDir, projectDir]) => live && setPaths({ configDir, projectDir }),
      (e) => live && setError(String(e?.message ?? e)),
    )
    return () => { live = false }
  }, [bridge, name])

  if (name === 'cost') return <CostPanel />
  if (name === 'mcp') return <McpPanel />
  if (!bridge) return <Notice>Reading Claude config files is not available in this build yet.</Notice>
  if (error) return <Notice tone="danger">{error}</Notice>
  if (!paths) return <Notice>Loading…</Notice>
  switch (name) {
    case 'hooks': return <HooksPanel bridge={bridge} paths={paths} />
    case 'permissions': return <PermissionsPanel bridge={bridge} paths={paths} />
    case 'agents': return <AgentsPanel bridge={bridge} paths={paths} />
    case 'memory': return <MemoryPanel bridge={bridge} paths={paths} />
    case 'context': return <ContextPanel bridge={bridge} paths={paths} usage={usage} />
  }
}

/**
 * Mount once near the app root. Opens when `openClaudeConfigPanel(name)` is
 * called. `bridge` falls back to the one registered with `setClaudeConfigBridge`.
 * `contextUsage` feeds /context from the active thread.
 */
export function ClaudeConfigPanel({ bridge, contextUsage }: { bridge?: ConfigFileBridge | null; contextUsage?: ThreadContextUsage }) {
  const name = useOpenClaudeConfigPanel()
  const registered = useClaudeConfigBridge()
  const info = name ? TITLES[name] : null
  return (
    <Modal open={name !== null} onClose={closeClaudeConfigPanel} size="lg" title={info?.title ?? ''} description={info?.description}>
      {name ? <Body name={name} bridge={bridge ?? registered} usage={contextUsage} /> : null}
    </Modal>
  )
}
