import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { createRequestGuard } from './concurrency'
import { appendMemoryNote, type ConfigFileBridge, estimateTokens, memoryConflict, memoryFiles } from './configFiles'
import { Notice, selectClass } from './shared'

type Paths = { configDir: string; projectDir: string | null }

export function MemoryPanel({ bridge, paths }: { bridge: ConfigFileBridge; paths: Paths }) {
  const files = memoryFiles(paths.configDir, paths.projectDir)
  const [id, setId] = useState(files[0].id)
  const file = files.find((f) => f.id === id) ?? files[0]
  const [text, setText] = useState<string | null>(null)
  const [saved, setSaved] = useState('') // what the editor last loaded or wrote
  const [conflict, setConflict] = useState(false)
  const [note, setNote] = useState('')
  const [error, setError] = useState<string | null>(null)
  const guard = useRef(createRequestGuard())
  const pathRef = useRef(file.path)
  pathRef.current = file.path
  const dirty = text !== null && text !== saved

  useEffect(() => {
    const req = guard.current.next()
    setText(null)
    setError(null)
    setConflict(false)
    bridge.readText(file.path).then(
      (t) => { if (guard.current.isCurrent(req)) { setText(t ?? ''); setSaved(t ?? '') } },
      (e) => { if (guard.current.isCurrent(req)) setError(String(e?.message ?? e)) },
    )
  }, [bridge, file.path])

  const switchFile = (next: string) => {
    if (dirty && !window.confirm('Discard unsaved changes to this file?')) return
    setId(next)
  }

  const save = async (force = false) => {
    if (text === null) return
    const path = file.path
    try {
      const disk = await bridge.readText(path)
      if (pathRef.current !== path) return
      if (!force && memoryConflict(saved, disk)) {
        setConflict(true)
        return
      }
      await bridge.writeText(path, text)
      if (pathRef.current !== path) return
      setSaved(text)
      setConflict(false)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save.')
    }
  }

  const reload = async () => {
    try {
      const t = (await bridge.readText(file.path)) ?? ''
      setText(t)
      setSaved(t)
      setConflict(false)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not read.')
    }
  }

  const addNote = async () => {
    if (!note.trim()) return
    const path = file.path
    try {
      const fresh = (await bridge.readText(path)) ?? ''
      const next = appendMemoryNote(fresh, note)
      await bridge.writeText(path, next)
      if (pathRef.current !== path) return
      setText(next)
      setSaved(next)
      setNote('')
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save.')
    }
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-2">
        <select aria-label="Memory file" className={selectClass} value={id} onChange={(e) => switchFile(e.target.value)}>
          {files.map((f) => <option key={f.id} value={f.id}>{f.label}</option>)}
        </select>
        <span className="text-[12px] text-ink-3">approx. {estimateTokens(text ?? '')} tokens</span>
      </div>
      <Notice>{file.path}</Notice>
      {text === null ? <Notice>Loading…</Notice> : (
        <>
          <textarea
            aria-label="Memory contents"
            rows={14}
            className="w-full resize-y rounded-control bg-bg px-3 py-2 font-mono text-[12px] text-ink ring-1 ring-border outline-none focus:ring-primary"
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
          {conflict ? (
            <Notice tone="danger">This file changed on disk since you opened it. Reload to see the new text, or overwrite it with yours.</Notice>
          ) : null}
          <div className="flex gap-2">
            {conflict ? (
              <>
                <Button variant="primary" onClick={() => void save(true)}>Overwrite</Button>
                <Button onClick={() => void reload()}>Reload</Button>
              </>
            ) : (
              <>
                <Button variant="primary" disabled={!dirty} onClick={() => void save()}>Save</Button>
                <Button disabled={!dirty} onClick={() => setText(saved)}>Revert</Button>
              </>
            )}
          </div>
          <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); void addNote() }}>
            <Input aria-label="Quick note" placeholder={dirty ? 'Save or revert your edits first' : 'Remember this (adds a bullet)'} disabled={dirty} value={note} onChange={(e) => setNote(e.target.value)} />
            <Button type="submit" variant="soft" disabled={dirty}>Add</Button>
          </form>
        </>
      )}
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>
  )
}
