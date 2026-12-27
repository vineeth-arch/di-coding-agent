import { useRouter, type ErrorComponentProps } from '@tanstack/react-router'
import { Component, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { useCopyAction } from '@/lib/useCopyAction'

type Level = 'app' | 'route' | 'card'

const MESSAGES: Record<Level, string> = {
  app: 'Design Insaeit Agent could not show this window.',
  route: 'This page could not be shown.',
  card: 'This message could not be shown.',
}

export function errorDetails(error: unknown): string {
  if (!(error instanceof Error)) return String(error)
  const head = `${error.name}: ${error.message}`
  return error.stack?.includes(head) ? error.stack : `${head}\n${error.stack ?? ''}`
}

export function ErrorNotice({ level, error, onRetry }: { level: Level; error: unknown; onRetry?: () => void }) {
  const { copied, copy } = useCopyAction(errorDetails(error))
  return (
    <div
      role="alert"
      className={level === 'card'
        ? 'my-2 flex flex-wrap items-center gap-2 rounded-card bg-danger-soft px-3 py-2 text-[13px] text-ink'
        : 'flex h-full min-h-40 flex-col items-center justify-center gap-3 p-6 text-center text-[13px] text-ink'}
    >
      <p className="text-pretty">{MESSAGES[level]}</p>
      <div className="flex gap-2">
        {onRetry ? <Button size="sm" variant="soft" onClick={onRetry}>Retry</Button> : null}
        {level === 'card' ? null : <Button size="sm" variant="soft" onClick={() => window.location.reload()}>Reload</Button>}
        <Button size="sm" onClick={() => void copy()}>{copied ? 'Copied' : 'Copy details'}</Button>
      </div>
    </div>
  )
}

// Keeps a render error inside one part of the window. A changed resetKey, or
// going back or forward, tries again.
export class ErrorBoundary extends Component<
  { level: Level; resetKey?: unknown; children: ReactNode },
  { failure: { error: unknown } | null }
> {
  state: { failure: { error: unknown } | null } = { failure: null }

  static getDerivedStateFromError(error: unknown) {
    return { failure: { error } }
  }

  private reset = () => {
    if (this.state.failure) this.setState({ failure: null })
  }

  componentDidMount() {
    window.addEventListener('popstate', this.reset)
    window.addEventListener('hashchange', this.reset)
  }

  componentWillUnmount() {
    window.removeEventListener('popstate', this.reset)
    window.removeEventListener('hashchange', this.reset)
  }

  componentDidUpdate(previous: { resetKey?: unknown }) {
    if (previous.resetKey !== this.props.resetKey) this.reset()
  }

  render() {
    const { level, children } = this.props
    const { failure } = this.state
    // Reloading is the only way on when the whole window failed.
    return failure ? <ErrorNotice level={level} error={failure.error} onRetry={level === 'app' ? undefined : this.reset} /> : children
  }
}

// The router's error component; it already resets on navigation.
export function RouteError({ error, reset }: ErrorComponentProps) {
  const router = useRouter()
  return (
    <ErrorNotice
      level="route"
      error={error}
      onRetry={() => {
        reset()
        void router.invalidate()
      }}
    />
  )
}
