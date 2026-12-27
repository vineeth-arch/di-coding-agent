import { useMutation, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { FolderKanban, GitBranch, Lock, OctagonX, RefreshCw, Wrench } from 'lucide-react'
import { useState } from 'react'
import { useShowAdvancedPages } from '@/components/settings/sections'
import { DevStudioPanel } from '@/components/studio/DevStudioPanel'
import { GitHubPanel } from '@/components/studio/GitHubPanel'
import { PrivacyPanel } from '@/components/studio/PrivacyPanel'
import { ProjectPanel } from '@/components/studio/ProjectPanel'
import { RecoveryPanel } from '@/components/studio/RecoveryPanel'
import { listedStudioTabs, studioSearch, type StudioTab } from '@/components/studio/studioTabs'
import { Button } from '@/components/ui/Button'
import { stopAllDIAgents } from '@/lib/api/dicoding'

export const Route = createFileRoute('/studio')({
  validateSearch: studioSearch,
  component: StudioPage,
})

const ICONS = { privacy: Lock, project: FolderKanban, github: GitBranch, devstudio: Wrench, recovery: RefreshCw }

// Providers, usage and tools each have one page in Settings.
const MOVED = [
  { section: 'providers', label: 'Providers' },
  { section: 'usage', label: 'Usage' },
  { section: 'tools', label: 'Tools' },
] as const

function StudioPage() {
  const { tab = 'privacy' } = Route.useSearch()
  const navigate = useNavigate()
  const [advanced] = useShowAdvancedPages()
  const [statusBanner, setStatusBanner] = useState<string | null>(null)
  const qc = useQueryClient()

  const stopAllMut = useMutation({
    mutationFn: stopAllDIAgents,
    onSuccess: (res) => {
      setStatusBanner(`Stopped ${res.stopped} active agent session(s).`)
      qc.invalidateQueries({ queryKey: ['di-devstudio'] })
    },
    onError: (err) => setStatusBanner(String(err)),
  })
  const open = (next: StudioTab) => void navigate({ to: '/studio', search: { tab: next } })

  return (
    <div className="flex h-full flex-col overflow-hidden bg-bg text-ink">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-3.5">
        <div>
          <h1 className="text-[16px] font-semibold tracking-tight">Design Insaeit Agent Studio</h1>
          <p className="flex flex-wrap items-center gap-x-1.5 text-[12px] text-ink-2">
            Now in Settings:
            {MOVED.map(({ section, label }) => (
              <button
                key={section}
                type="button"
                className="cursor-pointer underline hover:text-ink"
                onClick={() => void navigate({ to: '.', search: (prev) => ({ ...prev, settings: section }) })}
              >
                {label}
              </button>
            ))}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="danger"
            size="sm"
            onClick={() => stopAllMut.mutate()}
            disabled={stopAllMut.isPending}
          >
            <OctagonX size={14} />
            Stop All Agents
          </Button>
        </div>
      </header>

      <nav
        aria-label="Studio sections"
        className="flex gap-1 overflow-x-auto border-b border-border bg-panel/40 px-5 py-2"
      >
        {listedStudioTabs(tab, advanced).map(({ id, label }) => {
          const Icon = ICONS[id]
          return (
            <Button key={id} size="sm" variant="secondary" active={tab === id} aria-current={tab === id ? 'page' : undefined} onClick={() => open(id)}>
              <Icon size={14} />
              {label}
            </Button>
          )
        })}
      </nav>

      {statusBanner && (
        <div className="flex items-center justify-between border-b border-border bg-surface-2 px-5 py-2 text-[12px] text-ink">
          <span>{statusBanner}</span>
          <button
            type="button"
            onClick={() => setStatusBanner(null)}
            className="text-ink-2 hover:text-ink"
          >
            Dismiss
          </button>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto p-5">
        <div className="mx-auto flex max-w-[1040px] flex-col gap-5">
          {tab === 'devstudio' && <DevStudioPanel onNotice={setStatusBanner} />}
          {tab === 'recovery' && <RecoveryPanel onNotice={setStatusBanner} />}
          {tab === 'privacy' && <PrivacyPanel />}
          {tab === 'project' && <ProjectPanel />}
          {tab === 'github' && <GitHubPanel />}
        </div>
      </div>
    </div>
  )
}
