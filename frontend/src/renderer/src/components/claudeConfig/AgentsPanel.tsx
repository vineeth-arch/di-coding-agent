import { useCallback, useEffect, useState } from 'react'
import { Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { Segmented } from '@/components/ui/Segmented'
import { agentFileName, agentsDir, type AgentDoc, type ConfigFileBridge, joinPath, parseAgent, serializeAgent } from './configFiles'
import { Notice, Row } from './shared'

type Paths = { configDir: string; projectDir: string | null }
type Scope = 'user' | 'project'

const empty: AgentDoc = { name: '', description: '', tools: '', model: '', body: '' }

export function AgentsPanel({ bridge, paths }: { bridge: ConfigFileBridge; paths: Paths }) {
  const [scope, setScope] = useState<Scope>('user')
  const dir = agentsDir(scope, paths.configDir, paths.projectDir)
  const [files, setFiles] = useState<string[] | null>(null)
  const [editing, setEditing] = useState<{ file: string | null; original?: string; doc: AgentDoc } | null>(null)
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    setFiles(dir ? (await bridge.listDir(dir)).filter((f) => f.endsWith('.md')).sort() : [])
  }, [bridge, dir])

  useEffect(() => {
    setEditing(null)
    setFiles(null)
    refresh().catch((e) => setError(String(e?.message ?? e)))
  }, [refresh])

  const open = async (file: string) => {
    if (!dir) return
    const text = (await bridge.readText(joinPath(dir, file))) ?? ''
    setEditing({ file, original: text, doc: parseAgent(text) })
  }

  const save = async () => {
    if (!dir || !editing) return
    const file = editing.file ?? agentFileName(editing.doc.name)
    if (!file) return setError('Give the agent a name.')
    if (!editing.doc.description.trim()) return setError('A description tells Claude when to use this agent.')
    try {
      await bridge.writeText(joinPath(dir, file), serializeAgent(editing.doc, editing.original))
      setError(null)
      setEditing(null)
      await refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save.')
    }
  }

  const remove = async (file: string) => {
    if (!dir) return
    try {
      await bridge.removeFile(joinPath(dir, file))
      await refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not delete.')
    }
  }

  const set = (patch: Partial<AgentDoc>) => setEditing((cur) => (cur ? { ...cur, doc: { ...cur.doc, ...patch } } : cur))

  return (
    <div className="space-y-3">
      <Segmented<Scope>
        layoutId="agents-scope"
        value={scope}
        onChange={setScope}
        options={paths.projectDir ? [{ value: 'user', label: 'User' }, { value: 'project', label: 'Project' }] : [{ value: 'user', label: 'User' }]}
      />
      <Notice>{dir}</Notice>
      {editing ? (
        <div className="space-y-2">
          <Input aria-label="Name" placeholder="name" value={editing.doc.name} disabled={editing.file !== null} onChange={(e) => set({ name: e.target.value })} />
          <Input aria-label="Description" placeholder="When Claude should delegate to this agent" value={editing.doc.description} onChange={(e) => set({ description: e.target.value })} />
          <div className="flex gap-2">
            <Input aria-label="Tools" placeholder="Tools (blank = all), e.g. Read, Grep" value={editing.doc.tools} onChange={(e) => set({ tools: e.target.value })} />
            <Input aria-label="Model" className="w-40" placeholder="model" value={editing.doc.model} onChange={(e) => set({ model: e.target.value })} />
          </div>
          <textarea
            aria-label="System prompt"
            rows={10}
            className="w-full resize-y rounded-control bg-bg px-3 py-2 font-mono text-[12px] text-ink ring-1 ring-border outline-none focus:ring-primary"
            placeholder="System prompt"
            value={editing.doc.body}
            onChange={(e) => set({ body: e.target.value })}
          />
          <div className="flex gap-2">
            <Button variant="primary" onClick={() => void save()}>Save agent</Button>
            <Button onClick={() => { setEditing(null); setError(null) }}>Cancel</Button>
          </div>
        </div>
      ) : (
        <>
          {files === null ? <Notice>Loading…</Notice> : files.length === 0 ? <Notice>No agents here yet.</Notice> : (
            <ul className="rounded-card bg-surface">
              {files.map((f) => (
                <Row key={f}>
                  <button type="button" className="min-w-0 grow cursor-pointer truncate text-left text-[13px] text-ink hover:underline" onClick={() => void open(f)}>
                    {f.replace(/\.md$/, '')}
                  </button>
                  <IconButton variant="danger" aria-label={`Delete ${f}`} onClick={() => void remove(f)}><Trash2 size={14} /></IconButton>
                </Row>
              ))}
            </ul>
          )}
          <Button variant="soft" disabled={!dir} onClick={() => setEditing({ file: null, doc: empty })}>New agent</Button>
        </>
      )}
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>
  )
}
