import { Pencil, Trash2 } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent } from 'react'
import { Button } from '@/components/ui/Button'
import { placeComment, selectLines, type DiffComment, type LineRange } from '@/lib/diff/comments'
import type { DiffHunk } from '@/lib/diff/parseUnifiedDiff'

export interface DiffReview {
  path: string
  comments: DiffComment[]
  save: (comment: DiffComment) => void
  remove: (id: string) => void
}

export interface RowActions {
  down: (row: number, event: PointerEvent<HTMLButtonElement>) => void
  enter: (row: number) => void
  up: (row: number) => void
  click: (row: number, event: MouseEvent) => void
  key: (row: number, event: KeyboardEvent<HTMLButtonElement>) => void
  focus: (event: { currentTarget: HTMLButtonElement }) => void
}

type Span = { anchor: number; head: number }

export const rangeName = ({ side, start, end }: Pick<LineRange, 'side' | 'start' | 'end'>) =>
  `${side} ${end > start ? `lines ${start}–${end}` : `line ${start}`}`

// The line buttons of one file's table are one Tab stop; arrows move between them.
export function useLineComments(review: DiffReview | undefined, hunks: DiffHunk[], truncated?: boolean) {
  const table = useRef<HTMLTableElement>(null)
  const [span, setSpan] = useState<Span | null>(null)
  const [draft, setDraft] = useState<(DiffComment & { row: number }) | null>(null)
  const body = useRef('')
  const anchor = useRef<number | null>(null)
  const dragging = useRef<Span | null>(null)
  const latest = useRef({ review, hunks, truncated, span, draft })
  useLayoutEffect(() => {
    latest.current = { review, hunks, truncated, span, draft }
  })

  const buttons = () => Array.from(table.current?.querySelectorAll<HTMLButtonElement>('[data-line]') ?? [])
  const reviewing = Boolean(review)
  useLayoutEffect(() => {
    const all = buttons()
    if (all.length && !all.some((button) => button.tabIndex === 0)) all[0].tabIndex = 0
  }, [hunks, reviewing])

  // Only Cancel discards typed text: leaving an open editor any other way saves it.
  const [keep] = useState(() => () => {
    const { draft, review } = latest.current
    if (!draft || !review || !body.current.trim()) return
    const { row: _, ...comment } = draft
    review.save({ ...comment, body: body.current.trim() })
  })
  useEffect(() => keep, [keep])

  const [actions] = useState<RowActions>(() => {
    const open = (from: number, to: number) => {
      const { review, hunks, truncated } = latest.current
      const picked = selectLines(hunks, from, to, truncated)
      setSpan(null)
      if (!picked || !review) return
      const { rows, ...range } = picked
      keep()
      anchor.current = from
      body.current = ''
      setDraft({ ...range, id: crypto.randomUUID(), path: review.path, body: '', row: rows[1] })
    }
    const select = (next: Span | null) => {
      latest.current.span = next
      setSpan(next)
    }
    return {
      down(row, event) {
        if (event.button !== 0 || event.shiftKey) return
        // Touch keeps the pointer on the pressed button unless it is let go.
        event.currentTarget.releasePointerCapture?.(event.pointerId)
        dragging.current = { anchor: row, head: row }
        const end = () => {
          window.removeEventListener('pointerup', end)
          window.removeEventListener('pointercancel', end)
          if (dragging.current) select(null)
          dragging.current = null
        }
        window.addEventListener('pointerup', end)
        window.addEventListener('pointercancel', end)
      },
      enter(row) {
        if (!dragging.current) return
        dragging.current.head = row
        select({ ...dragging.current })
      },
      up(row) {
        const drag = dragging.current
        if (!drag) return
        dragging.current = null
        // A press and release on one line arrives as a click.
        if (drag.anchor !== row) open(drag.anchor, row)
        else select(null)
      },
      click(row, event) {
        const picked = latest.current.span
        if (event.shiftKey && anchor.current !== null) open(anchor.current, row)
        else open(picked?.head === row ? picked.anchor : row, row)
      },
      key(row, event) {
        const step = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : 0
        if (!step) return
        event.preventDefault()
        const next = buttons()[row + step]
        if (!next) return
        next.focus()
        select(event.shiftKey ? { anchor: latest.current.span?.anchor ?? row, head: row + step } : null)
      },
      focus(event) {
        for (const button of buttons()) button.tabIndex = button === event.currentTarget ? 0 : -1
      },
    }
  })

  const close = () => {
    if (draft) buttons()[draft.row]?.focus()
    setDraft(null)
  }
  const editor = draft && review ? (
    <CommentEditor
      label={`Comment on ${rangeName(draft)}`}
      initial={body.current}
      onChange={(value) => (body.current = value)}
      onSave={(value) => {
        const { row: _, ...comment } = draft
        review.save({ ...comment, body: value })
        close()
      }}
      onCancel={close}
    />
  ) : null

  const after = new Map<number, React.ReactNode[]>()
  const outdated: React.ReactNode[] = []
  if (review) {
    for (const comment of review.comments) {
      const place = placeComment(hunks, comment, truncated)
      const card = (
        <CommentCard key={comment.id} comment={comment} place={place} save={review.save} remove={review.remove} />
      )
      if (place) after.set(place.row, [...(after.get(place.row) ?? []), card])
      else outdated.push(card)
    }
  }
  if (draft && editor) {
    const place = placeComment(hunks, draft, truncated)
    const node = <div key={draft.id}>{editor}</div>
    if (place) after.set(place.row, [...(after.get(place.row) ?? []), node])
    else outdated.push(node)
  }

  return {
    table,
    actions: review ? actions : undefined,
    selected: (row: number) => Boolean(span && row >= Math.min(span.anchor, span.head) && row <= Math.max(span.anchor, span.head)),
    after,
    outdated,
  }
}

export function CommentCard({ comment, place, save, remove }: {
  comment: DiffComment
  place: { start: number; end: number } | null
  save: (comment: DiffComment) => void
  remove: (id: string) => void
}) {
  const [editing, setEditing] = useState(false)
  const name = rangeName({ ...comment, ...place })
  if (editing) {
    return (
      <CommentEditor
        label={`Comment on ${name}`}
        initial={comment.body}
        onSave={(body) => {
          save({ ...comment, body })
          setEditing(false)
        }}
        onCancel={() => setEditing(false)}
      />
    )
  }
  return (
    <div className="m-2 rounded-card border border-border bg-surface px-3 py-2 font-sans text-[12px]">
      <div className="flex items-center gap-2 text-ink-3">
        <span className="min-w-0 flex-1 truncate">
          {place ? null : <span className="mr-1.5 text-danger">Outdated</span>}
          {name}
        </span>
        <Button size="sm" aria-label={`Edit comment on ${name}`} onClick={() => setEditing(true)}>
          <Pencil size={12} aria-hidden />
        </Button>
        <Button size="sm" variant="danger" aria-label={`Delete comment on ${name}`} onClick={() => remove(comment.id)}>
          <Trash2 size={12} aria-hidden />
        </Button>
      </div>
      {place ? null : (
        <pre className="my-1 max-h-40 overflow-auto rounded bg-bg/65 px-2 py-1 font-mono whitespace-pre text-ink-3">{comment.lines.join('\n')}</pre>
      )}
      <p className="break-words whitespace-pre-wrap text-ink">{comment.body}</p>
    </div>
  )
}

function CommentEditor({ label, initial, onChange, onSave, onCancel }: {
  label: string
  initial: string
  onChange?: (value: string) => void
  onSave: (body: string) => void
  onCancel: () => void
}) {
  const [value, setValue] = useState(initial)
  const save = () => {
    if (value.trim()) onSave(value.trim())
  }
  return (
    <div data-escape-surface="" className="m-2 rounded-card border border-border bg-surface p-2 font-sans text-[12px]">
      <textarea
        autoFocus
        rows={3}
        aria-label={`${label} text`}
        placeholder={label}
        value={value}
        onChange={(event) => {
          setValue(event.target.value)
          onChange?.(event.target.value)
        }}
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            event.preventDefault()
            event.stopPropagation()
            onCancel()
          } else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
            event.preventDefault()
            save()
          }
        }}
        className="block w-full resize-y bg-transparent text-ink outline-none placeholder:text-ink-3"
      />
      <div className="mt-1 flex justify-end gap-1">
        <Button size="sm" onClick={onCancel}>Cancel</Button>
        <Button size="sm" variant="primary" disabled={!value.trim()} onClick={save}>Save</Button>
      </div>
    </div>
  )
}
