import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { appendMemoryNote, type ConfigFileBridge, estimateTokens, memoryFiles } from './configFiles'
import { Notice, selectClass } from './shared'

type Paths = { configDir: string; projectDir: string | null }

export function MemoryPanel({ bridge, paths }: { bridge: ConfigFileBridge; paths: Paths }) {
  const files = memoryFiles(paths.configDir, paths.projectDir)
  const [id, setId] = useState(files[0].id)
  const file = files.find((f) => f.id === id) ?? files[0]
  const [text, setText] = useState<string | null>(null)
  const [saved, setSaved] = useState('')
  const [note, setNote] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    setText(null)
    setError(null)
    bridge.readText(file.path).then(
      (t) => { setText(t ?? ''); setSaved(t ?? '') },
      (e) => setError(String(e?.message ?? e)),
    )
  }, [bridge, file.path])

  const write = async (next: string) => {
    try {
      await bridge.writeText(file.path, next)
      setText(next)
      setSaved(next)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save.')
    }
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-2">
        <select aria-label="Memory file" className={selectClass} value={id} onChange={(e) => setId(e.target.value)}>
          {files.map((f) => <option key={f.id} value={f.id}>{f.label}</option>)}
        </select>
        <span className="text-[12px] text-ink-3">approx. {estimateTokens(text ?? '')} tokens</span>
      </div>
      <Notice>{file.path}{saved === '' && text === '' ? ' (new file)' : ''}</Notice>
      {text === null ? <Notice>Loading…</Notice> : (
        <>
          <textarea
            aria-label="Memory contents"
            rows={14}
            className="w-full resize-y rounded-control bg-bg px-3 py-2 font-mono text-[12px] text-ink ring-1 ring-border outline-none focus:ring-primary"
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
          <div className="flex gap-2">
            <Button variant="primary" disabled={text === saved} onClick={() => void write(text)}>Save</Button>
            <Button disabled={text === saved} onClick={() => setText(saved)}>Revert</Button>
          </div>
          <form
            className="flex gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (!note.trim()) return
              void write(appendMemoryNote(text, note)).then(() => setNote(''))
            }}
          >
            <Input aria-label="Quick note" placeholder="Remember this (adds a bullet)" value={note} onChange={(e) => setNote(e.target.value)} />
            <Button type="submit" variant="soft">Add</Button>
          </form>
        </>
      )}
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>
  )
}
