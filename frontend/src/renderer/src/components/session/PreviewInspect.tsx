import { useEffect, useState } from 'react'
import { Copy, X } from 'lucide-react'
import { inspectElement, type InspectDescriptor, type InspectResult } from '@/lib/api/designInspect'
import type { PreviewWebviewElement } from './previewWebview'
import {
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

/**
 * Drives inspect mode on a webview and shows the resolved source. Renders nothing while inactive.
 * `onExit` is called when the user presses Escape in the page or dismisses the popover.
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

  useEffect(() => {
    if (!active || !webview || !projectId) return
    const nonce = newInspectNonce()
    const controller = new AbortController()
    const onMessage = (event: Event) => {
      const msg = parseInspectMessage((event as Event & { message?: string }).message ?? '', nonce)
      if (!msg) return
      if (msg.kind === 'cancel') {
        onExit()
        return
      }
      setState({ phase: 'loading', descriptor: msg.descriptor })
      inspectElement(projectId, msg.descriptor, controller.signal).then(
        (result) => setState({ phase: 'done', descriptor: msg.descriptor, result }),
        (err: unknown) => {
          if (controller.signal.aborted) return
          setState({ phase: 'error', message: err instanceof Error ? err.message : String(err) })
        },
      )
    }
    webview.addEventListener('console-message', onMessage)
    webview.executeJavaScript(buildInspectScript(nonce), true).catch((err: unknown) => {
      setState({ phase: 'error', message: err instanceof Error ? err.message : String(err) })
    })
    return () => {
      controller.abort()
      webview.removeEventListener('console-message', onMessage)
      webview.executeJavaScript(INSPECT_STOP_SCRIPT, true).catch(() => undefined)
      setState({ phase: 'idle' })
    }
  }, [active, webview, projectId, onExit])

  if (!active) return null

  const source = state.phase === 'done' ? state.result.source : undefined
  const copy = (text: string) => {
    void navigator.clipboard?.writeText(text).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }

  return (
    <div
      role="region"
      aria-label="Inspect result"
      className="absolute bottom-2 left-2 right-2 z-30 max-h-[45%] overflow-auto rounded-md border border-border bg-surface p-3 text-[12px] text-ink shadow-lg"
      onKeyDown={(event) => {
        if (event.key === 'Escape') onExit()
      }}
    >
      <div className="flex items-start justify-between gap-2">
        <p className="font-medium">Inspect element</p>
        <button type="button" aria-label="Exit inspect mode" onClick={onExit} className="cursor-pointer text-ink-3 hover:text-ink">
          <X size={14} />
        </button>
      </div>
      {!projectId ? (
        <p role="status" className="mt-1 text-ink-3">Inspect needs a project</p>
      ) : state.phase === 'idle' ? (
        <p role="status" className="mt-1 text-ink-3">Click an element in the preview. Press Escape to exit.</p>
      ) : state.phase === 'loading' ? (
        <p role="status" className="mt-1 text-ink-3">Finding source for &lt;{state.descriptor.tag}&gt;...</p>
      ) : state.phase === 'error' ? (
        <p role="alert" className="mt-1 text-danger">{state.message}</p>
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
              {state.result.candidates.map((c) => (
                <li key={`${c.file}:${c.line}`} className="rounded bg-bg/60 p-1.5">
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
  )
}
