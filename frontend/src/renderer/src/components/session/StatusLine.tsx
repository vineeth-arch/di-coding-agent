import { stripAnsi } from './toolPresentation'

// Renders `agent_session.status_line` (ANSI stripped) as one quiet footer line.
export function StatusLine({ text }: { text?: string }) {
  const clean = text ? stripAnsi(text).replace(/\s+/g, ' ').trim() : ''
  if (!clean) return null
  return <p className="truncate px-1 font-mono text-[11px] text-ink-3" title={clean}>{clean}</p>
}
