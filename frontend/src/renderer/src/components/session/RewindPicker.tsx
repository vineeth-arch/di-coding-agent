import { useEffect, useState } from 'react'
import { useToast } from '@/components/ui/toast'
import { ApiError } from '@/lib/api/response'
import { get, post } from '@/lib/api/client'

export interface RewindCheckpoint { id: string; message_id: string; commit_sha: string; created_at: string }
export type RewindRestore = 'both' | 'code' | 'conversation'

const choices: Array<[RewindRestore, string]> = [
  ['both', 'Code and conversation'],
  ['conversation', 'Conversation'],
  ['code', 'Code'],
]
const notAvailable = 'Rewind is not available yet'

// Lists the user messages that have a checkpoint; picking one and a restore
// kind calls POST /v1/threads/{id}/rewind. Esc closes. A 501 (backend not
// landed) shows "Rewind is not available yet".
export function RewindPicker({
  threadId,
  messages,
  onClose,
  onRewound,
}: {
  threadId: string
  /** user messages of the thread, newest last */
  messages: Array<{ id: string; text: string }>
  onClose: () => void
  onRewound?: (threadId: string) => void
}) {
  const toast = useToast()
  const [checkpoints, setCheckpoints] = useState<RewindCheckpoint[] | null>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const fail = (err: unknown) => toast(err instanceof ApiError && err.status === 501 ? notAvailable : err instanceof Error ? err.message : 'Rewind failed', 'danger')

  useEffect(() => {
    get<{ checkpoints: RewindCheckpoint[] | null }>(`/v1/threads/${encodeURIComponent(threadId)}/checkpoints`)
      .then((r) => setCheckpoints(r.checkpoints ?? []))
      .catch((err) => { fail(err); onClose() })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [threadId])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      onClose()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [onClose])

  const rewind = async (checkpointId: string, restore: RewindRestore) => {
    setBusy(true)
    try {
      const r = await post<{ thread_id: string }>(`/v1/threads/${encodeURIComponent(threadId)}/rewind`, { checkpoint_id: checkpointId, restore })
      onRewound?.(r.thread_id)
      onClose()
    } catch (err) {
      fail(err)
      setBusy(false)
    }
  }

  const rows = (checkpoints ?? []).flatMap((cp) => {
    const message = messages.find((m) => m.id === cp.message_id)
    return message ? [{ cp, text: message.text }] : []
  }).reverse()

  return (
    <div role="dialog" aria-label="Rewind to a checkpoint" className="mb-2 max-h-64 overflow-y-auto rounded-[12px] bg-surface p-1.5 shadow-lg">
      <p className="px-2.5 pt-1 pb-1.5 text-xs font-medium text-ink-3">Rewind to a message</p>
      {checkpoints === null ? <p className="px-2.5 py-2 text-sm text-ink-3">Loading…</p> : null}
      {checkpoints && rows.length === 0 ? <p className="px-2.5 py-2 text-sm text-ink-3">No checkpoints yet</p> : null}
      {rows.map(({ cp, text }) => (
        <div key={cp.id}>
          <button
            type="button"
            disabled={busy}
            onClick={() => setSelected(selected === cp.id ? null : cp.id)}
            className="block w-full cursor-pointer truncate rounded-lg px-2.5 py-1.5 text-left text-sm text-ink transition-colors duration-150 hover:bg-surface-2"
          >
            {text}
          </button>
          {selected === cp.id ? (
            <div className="flex flex-wrap gap-1.5 px-2.5 pb-1.5">
              {choices.map(([restore, label]) => (
                <button
                  key={restore}
                  type="button"
                  disabled={busy}
                  onClick={() => void rewind(cp.id, restore)}
                  className="cursor-pointer rounded-full bg-bg px-2.5 py-1 text-xs font-medium text-ink-2 transition-[background-color,color,transform] duration-150 hover:bg-primary-soft hover:text-primary active:scale-[0.97] disabled:opacity-60"
                >
                  {label}
                </button>
              ))}
            </div>
          ) : null}
        </div>
      ))}
    </div>
  )
}
