import type { ReactNode } from 'react'
import { Segmented } from '@/components/ui/Segmented'
import { SCOPE_LABEL, type SettingsScope } from './configFiles'
import type { FileState } from './useConfigFile'

export function ScopePicker({
  value,
  onChange,
  hasProject,
  id,
}: {
  value: SettingsScope
  onChange: (s: SettingsScope) => void
  hasProject: boolean
  id: string
}) {
  const scopes: SettingsScope[] = hasProject ? ['user', 'project', 'local'] : ['user']
  return (
    <Segmented
      layoutId={id}
      value={value}
      onChange={onChange}
      options={scopes.map((s) => ({ value: s, label: SCOPE_LABEL[s] }))}
    />
  )
}

export function Notice({ tone = 'muted', children }: { tone?: 'muted' | 'danger'; children: ReactNode }) {
  return (
    <p
      role={tone === 'danger' ? 'alert' : undefined}
      className={`text-pretty text-[12px] ${tone === 'danger' ? 'text-danger' : 'text-ink-3'}`}
    >
      {children}
    </p>
  )
}

/** Renders the shared loading/error states; calls `children` only when ready. */
export function FileGate({ state, children }: { state: FileState; children: (s: Extract<FileState, { status: 'ready' }>) => ReactNode }) {
  if (state.status === 'loading') return <Notice>Loading…</Notice>
  if (state.status === 'missing-path') return <Notice>Open a project to edit its .claude settings.</Notice>
  if (state.status === 'error') return <Notice tone="danger">{state.message}</Notice>
  return <>{children(state)}</>
}

export function Row({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <li className={`flex items-center gap-2 border-t border-border px-3 py-2 first:border-t-0 ${className}`}>
      {children}
    </li>
  )
}

export const selectClass =
  'h-8 rounded-control bg-bg px-2 text-[13px] text-ink ring-1 ring-border outline-none focus:ring-primary'
