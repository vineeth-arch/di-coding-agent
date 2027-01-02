import { LoaderCircle, Sparkles } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { post } from '@/lib/api/client'

// A commit message lives in `body`; a pull request uses both.
export type RepoText = { title: string; body: string }

const EMPTY: RepoText = { title: '', body: '' }
const TEXTAREA = 'w-full resize-y rounded-control bg-bg px-3 py-2 text-[13px] text-ink ring-1 ring-border outline-none placeholder:text-ink-3 focus:ring-primary'

// Asks the thread's agent for text and puts it in the editable fields. `value`
// null means they are still closed. Typed text is only replaced on request.
export function RepoDraft({
  sessionId,
  kind,
  value,
  onChange,
}: {
  sessionId: string
  kind: 'commit' | 'pr'
  value: RepoText | null
  onChange: (value: RepoText) => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [offer, setOffer] = useState<RepoText | null>(null)
  const request = useRef<AbortController | null>(null)
  const latest = useRef(value)
  latest.current = value
  useEffect(() => () => request.current?.abort(), [])

  const draft = async () => {
    const own = new AbortController()
    request.current = own
    onChange(latest.current ?? EMPTY)
    setBusy(true)
    setError('')
    setNote('')
    setOffer(null)
    try {
      const reply = await post<RepoText & { note?: string }>(`/v1/threads/${sessionId}/committext`, { kind }, own.signal)
      const next = kind === 'pr'
        ? { title: reply.title, body: reply.body }
        : { title: '', body: [reply.title, reply.body].filter(Boolean).join('\n\n') }
      setNote(reply.note ?? '')
      if (latest.current?.title.trim() || latest.current?.body.trim()) setOffer(next)
      else onChange(next)
    } catch (err) {
      if (!own.signal.aborted) setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const label = kind === 'pr' ? 'Draft title and description' : 'Draft commit message'
  return (
    <div className="flex flex-col gap-1.5 px-2.5 py-1">
      {value && kind === 'pr' ? (
        <Input
          aria-label="Pull request title"
          placeholder="Pull request title"
          value={value.title}
          onChange={(event) => onChange({ ...value, title: event.target.value })}
        />
      ) : null}
      {value ? (
        <textarea
          aria-label={kind === 'pr' ? 'Pull request description' : 'Commit message'}
          placeholder={kind === 'pr' ? 'Description' : 'Defaults to the thread title'}
          rows={3}
          className={TEXTAREA}
          value={value.body}
          onChange={(event) => onChange({ ...value, body: event.target.value })}
        />
      ) : null}
      {error ? <p role="alert" className="text-[12px] leading-snug text-danger">{error}</p> : null}
      {note ? <p role="status" className="text-[12px] leading-snug text-ink-3">{note}</p> : null}
      {offer ? (
        <div role="group" aria-label="New draft" className="flex flex-col gap-1.5 rounded-control bg-surface-2 p-2">
          <p className="max-h-32 overflow-y-auto whitespace-pre-wrap text-[12px] text-ink-2">{[offer.title, offer.body].filter(Boolean).join('\n\n')}</p>
          <div className="flex gap-1.5">
            <Button size="sm" variant="soft" onClick={() => { onChange(offer); setOffer(null) }}>Use draft</Button>
            <Button size="sm" variant="ghost" onClick={() => setOffer(null)}>Keep mine</Button>
          </div>
        </div>
      ) : null}
      <Button size="sm" variant="ghost" className="self-start" onClick={() => (busy ? request.current?.abort() : void draft())}>
        {busy ? <LoaderCircle size={13} className="animate-spin" aria-hidden /> : <Sparkles size={13} aria-hidden />}
        {busy ? 'Cancel draft' : label}
      </Button>
    </div>
  )
}
