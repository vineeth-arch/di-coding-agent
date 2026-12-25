import { useEffect, useRef, useState } from 'react'
import { Copy, X } from 'lucide-react'
import { inspectElement, type InspectDescriptor, type InspectResult } from '@/lib/api/designInspect'
import type { PreviewNavigationEvent, PreviewWebviewElement } from './previewWebview'
import {
  INSPECT_MIN_PICK_MS,
  INSPECT_STOP_SCRIPT,
  buildInspectScript,
  newInspectNonce,
  parseInspectMessage,
} from './previewInspectScript'

type State =
  | { phase: 'idle' }
  | { phase: 'loading'; descriptor: InspectDescriptor }
  | { phase: 'done'; descriptor: InspectDescriptor; result: InspectResult }
  | { phase: 'error'; message: string }

function statusText(active: boolean, projectId: string | undefined, state: State): string {
  if (!active) return ''
  if (!projectId) return 'Inspect needs a project'
  switch (state.phase) {
    case 'idle': return 'Inspect mode on. Click an element in the preview. Press Escape to exit.'
    case 'loading': return `Finding source for ${state.descriptor.tag}`
    case 'error': return `Inspect failed: ${state.message}`
    case 'done': return state.result.source ? `Source found: ${state.result.source.file} line ${state.result.source.line}` : 'No exact source found.'
  }
}

/**
 * Drives inspect mode on a webview and shows the resolved source. The previewed page is treated as hostile.
 * `onExit` is called on Escape, on main-frame navigation, or when the user dismisses the popover.
 */
export function PreviewInspect({
  webview,
  active,
  projectId,
  onExit,
}: {
  webview: PreviewWebviewElement | null
  active: boolean
  projectId?: string
  onExit: () => void
}) {
  const [state, setState] = useState<State>({ phase: 'idle' })
  const [copied, setCopied] = useState(false)
  const copyTimer = useRef<number | undefined>(undefined)
  const phaseRef = useRef<State['phase']>('idle')
  const token = useRef(0)
  const controller = useRef<AbortController | null>(null)
  const lastPick = useRef(-Infinity)

  const update = (next: State) => {
    phaseRef.current = next.phase
    setState(next)
  }

  useEffect(() => () => window.clearTimeout(copyTimer.current), [])

  useEffect(() => {
    if (!active || !webview || !projectId) return
    const nonce = newInspectNonce()
    let disposed = false
    const tokens = token
    const requests = controller
    const onMessage = (event: Event) => {
      const msg = parseInspectMessage((event as Event & { message?: string }).message ?? '', nonce)
      if (!msg) return
      if (msg.kind === 'cancel') {
        onExit()
        return
      }
      const now = performance.now()
      if (now - lastPick.current < INSPECT_MIN_PICK_MS || phaseRef.current === 'loading') return
      lastPick.current = now
      controller.current?.abort()
      const own = new AbortController()
      controller.current = own
      const mine = ++token.current
      const stale = () => disposed || own.signal.aborted || mine !== token.current
      update({ phase: 'loading', descriptor: msg.descriptor })
      inspectElement(projectId, msg.descriptor, own.signal).then(
        (result) => {
          if (!stale()) update({ phase: 'done', descriptor: msg.descriptor, result })
        },
        (err: unknown) => {
          if (!stale()) update({ phase: 'error', message: err instanceof Error ? err.message : String(err) })
        },
      )
    }
    const onNavigate = (event: Event) => {
      const nav = event as PreviewNavigationEvent
      if (nav.isMainFrame && !nav.isInPlace) onExit()
    }
    const onDomReady = () => onExit()
    webview.addEventListener('console-message', onMessage)
    webview.addEventListener('did-start-navigation', onNavigate)
    webview.addEventListener('dom-ready', onDomReady)
    webview.executeJavaScript(buildInspectScript(nonce), true).catch((err: unknown) => {
      if (disposed) return
      update({ phase: 'error', message: err instanceof Error ? err.message : String(err) })
    })
    return () => {
      disposed = true
      tokens.current++
      requests.current?.abort()
      requests.current = null
      webview.removeEventListener('console-message', onMessage)
      webview.removeEventListener('did-start-navigation', onNavigate)
      webview.removeEventListener('dom-ready', onDomReady)
      webview.executeJavaScript(INSPECT_STOP_SCRIPT, true).catch(() => undefined)
      update({ phase: 'idle' })
    }
  }, [active, webview, projectId, onExit])

  useEffect(() => {
    if (!active) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onExit()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [active, onExit])

  const live = (
    <p aria-live="polite" role="status" className="sr-only">{statusText(active, projectId, state)}</p>
  )
  if (!active) return live

  const source = state.phase === 'done' ? state.result.source : undefined
  const copy = (text: string) => {
    void navigator.clipboard?.writeText(text).then(() => {
      setCopied(true)
      window.clearTimeout(copyTimer.current)
      copyTimer.current = window.setTimeout(() => setCopied(false), 1500)
    })
  }

  return (
    <>
      {live}
      <div
        role="region"
        aria-label="Inspect result"
        className="absolute bottom-2 left-2 right-2 z-30 max-h-[45%] overflow-auto rounded-md border border-border bg-surface p-3 text-[12px] text-ink shadow-lg"
      >
        <div className="flex items-start justify-between gap-2">
          <p className="font-medium">Inspect element</p>
          <button type="button" aria-label="Exit inspect mode" onClick={onExit} className="cursor-pointer text-ink-3 hover:text-ink">
            <X size={14} />
          </button>
        </div>
        {!projectId ? (
          <p className="mt-1 text-ink-3">Inspect needs a project</p>
        ) : state.phase === 'idle' ? (
          <p className="mt-1 text-ink-3">Click an element in the preview. Press Escape to exit.</p>
        ) : state.phase === 'loading' ? (
          <p className="mt-1 text-ink-3">Finding source for &lt;{state.descriptor.tag}&gt;...</p>
        ) : state.phase === 'error' ? (
          <p className="mt-1 text-danger">{state.message}</p>
        ) : (
          <div className="mt-1 space-y-2">
            {source ? (
              <div className="flex items-center gap-2">
                <code className="min-w-0 flex-1 break-all font-mono">{source.file}:{source.line}</code>
                <button
                  type="button"
                  aria-label="Copy path"
                  onClick={() => copy(`${source.file}:${source.line}`)}
                  className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 text-ink-2 hover:bg-surface-2"
                >
                  <Copy size={12} /> {copied ? 'Copied' : 'Copy path'}
                </button>
              </div>
            ) : (
              <p className="text-ink-3">No exact source found.</p>
            )}
            {state.result.candidates.length > 0 ? (
              <ul aria-label="Candidates" className="space-y-1.5">
                {state.result.candidates.map((c, i) => (
                  <li key={i} className="rounded bg-bg/60 p-1.5">
                    <div className="flex items-center justify-between gap-2">
                      <code className="min-w-0 break-all font-mono">{c.file}:{c.line}</code>
                      <button
                        type="button"
                        aria-label={`Copy path ${c.file}:${c.line}`}
                        onClick={() => copy(`${c.file}:${c.line}`)}
                        className="shrink-0 cursor-pointer rounded px-1 text-ink-3 hover:bg-surface-2 hover:text-ink"
                      >
                        Copy path
                      </button>
                    </div>
                    <pre className="mt-0.5 overflow-x-auto whitespace-pre-wrap font-mono text-ink-3">{c.snippet}</pre>
                  </li>
                ))}
              </ul>
            ) : null}
            {state.result.truncated ? <p className="text-ink-3">Results truncated.</p> : null}
          </div>
        )}
      </div>
    </>
  )
}
