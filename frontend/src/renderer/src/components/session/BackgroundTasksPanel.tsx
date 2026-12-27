import { backgroundTasks, type DisplayToolCall } from './toolPresentation'

const DOT = { running: 'bg-running animate-pulse', failed: 'bg-destructive', done: 'bg-ink-3' } as const
const WORD = { running: 'running in background', failed: 'failed', done: 'finished' } as const

// Lists tool calls flagged runtime.background with status and output tail.
export function BackgroundTasksPanel({ calls }: { calls: DisplayToolCall[] }) {
  const tasks = backgroundTasks(calls)
  if (!tasks.length) return null
  return (
    <section aria-label="Background tasks" className="flex flex-col gap-1.5 text-[12px]">
      {tasks.map((task) => (
        <div key={task.id} className="rounded-control bg-list-hover/60 px-2.5 py-1.5">
          <div className="flex items-center gap-2 text-ink-2">
            <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${DOT[task.status]}`} />
            <span className="min-w-0 flex-1 truncate font-mono">{task.label}</span>
            <span className="shrink-0 text-ink-3">{WORD[task.status]}</span>
          </div>
          {task.outputTail ? <pre className="mt-1 max-h-16 overflow-hidden whitespace-pre-wrap break-words font-mono text-[11px] text-ink-3">{task.outputTail}</pre> : null}
        </div>
      ))}
    </section>
  )
}
