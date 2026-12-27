import { Check, LoaderCircle, ShieldCheck, X } from 'lucide-react'
import { useState } from 'react'
import { answerSessionInteractiveResponse } from '@/lib/api/sessions'
import type { ACPPermission, SessionEvent } from '@/lib/api/types'
import { useOverflowing } from '@/lib/hooks/useOverflowing'

export function SupervisedLabel() {
  return (
    <span
      title="Nothing runs or changes until you allow it"
      className="inline-flex shrink-0 items-center gap-1 rounded border border-border bg-bg px-1.5 py-px text-[11px] text-ink-2"
    >
      <ShieldCheck className="size-3" aria-hidden />
      Supervised
    </span>
  )
}

// A supervised thread's request to run a command or change files.
export function ToolPermissionCard({ event, resolution }: { event: SessionEvent; resolution?: ACPPermission }) {
  const permission = event.permission
  const [localSelection, setLocalSelection] = useState('')
  const [submitting, setSubmitting] = useState('')
  const [error, setError] = useState('')
  const [ref, overflowing] = useOverflowing([permission?.detail])
  if (!permission) return null

  const selected = localSelection || resolution?.selected_option_id || permission.selected_option_id || ''
  const status = resolution?.status || permission.status
  const cancelled = status === 'cancelled'
  const allowed = permission.options?.find((option) => option.id === selected)?.kind?.startsWith('allow')
  const subject = permission.tool_kind === 'execute' ? 'Command' : ['edit', 'delete', 'move'].includes(permission.tool_kind ?? '') ? 'Change' : 'Request'
  const detail = permission.detail ?? ''

  const choose = async (optionID: string) => {
    setSubmitting(optionID)
    setError('')
    try {
      await answerSessionInteractiveResponse(event.session_id, { request_id: permission.id, option_id: optionID })
      setLocalSelection(optionID)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Permission response failed.')
    } finally {
      setSubmitting('')
    }
  }

  return (
    <div role="group" aria-label={`Permission: ${permission.title || subject}`} className="rounded-card border border-border bg-surface px-3 py-2.5">
      <div className="flex items-start justify-between gap-3">
        <p className="min-w-0 break-words text-sm font-medium text-ink">{permission.title || 'Permission requested'}</p>
        {selected ? (
          <span className={`inline-flex shrink-0 items-center gap-1 text-[12px] ${allowed ? 'text-ok' : 'text-danger'}`}>
            {allowed ? <Check className="size-3.5" aria-hidden /> : <X className="size-3.5" aria-hidden />}
            {allowed ? 'Allowed' : 'Denied'}
          </span>
        ) : cancelled ? (
          <span className="inline-flex shrink-0 items-center gap-1 text-[12px] text-danger">
            <X className="size-3.5" aria-hidden />
            Cancelled
          </span>
        ) : null}
      </div>
      <div
        ref={ref}
        tabIndex={0}
        role="region"
        aria-label={`${subject} to allow or deny`}
        className="mt-2 max-h-72 overflow-auto rounded-control border border-border bg-bg px-2.5 py-2"
      >
        <pre className="whitespace-pre-wrap break-all font-mono text-[12px] text-ink">{detail}</pre>
      </div>
      {overflowing ? (
        <p className="mt-1 text-[11px] text-ink-3">{`${detail.split('\n').length} lines. Scroll to read all of it.`}</p>
      ) : null}
      {!selected && !cancelled ? (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {permission.options?.map((option) => (
            <button
              key={option.id}
              type="button"
              disabled={Boolean(submitting)}
              onClick={() => void choose(option.id)}
              className="inline-flex h-7 items-center gap-1.5 rounded-full border border-border bg-bg px-2.5 text-[12px] font-medium text-ink transition hover:border-primary hover:text-primary disabled:cursor-not-allowed disabled:opacity-60"
            >
              {submitting === option.id ? <LoaderCircle className="size-3.5 animate-spin" aria-hidden /> : null}
              {option.kind === 'allow_once' ? 'Allow' : option.kind === 'reject_once' ? 'Deny' : option.name}
            </button>
          ))}
        </div>
      ) : null}
      {error ? <p role="alert" className="mt-2 text-[12px] text-danger">{error}</p> : null}
    </div>
  )
}
