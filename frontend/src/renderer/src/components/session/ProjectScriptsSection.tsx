import { useMutation, useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/toast'
import { ApiError } from '@/lib/api/client'
import type { Session } from '@/lib/api/types'
import { usePreviewLink } from './MessageMarkdown'
import { OverviewDisclosureSection } from './OverviewRuns'
import { projectScriptsApi, type SavedCommands, type ScriptRun } from './projectScripts'

type Confirm = { id: string; folder: string; text: string }

const outputClass = 'mt-1.5 max-h-40 overflow-auto rounded-control bg-surface-2 p-2 font-mono text-[11px] whitespace-pre-wrap break-all text-ink-2'

// This project's setup and dev commands, and the servers running for this thread.
export function ProjectScriptsSection({ session }: { session: Session }) {
  const api = projectScriptsApi(session.id)
  const toast = useToast()
  const openPreview = usePreviewLink()
  const [open, setOpen] = useState(true)
  const [editing, setEditing] = useState(false)
  const [confirm, setConfirm] = useState<Confirm | null>(null)
  const [outputOf, setOutputOf] = useState('')
  const scripts = useQuery({
    queryKey: ['project-scripts', session.id],
    queryFn: api.overview,
    refetchInterval: (query) => (query.state.data?.runs.some((run) => run.status === 'running') ? 2000 : false),
  })
  const output = useQuery({
    queryKey: ['project-scripts', session.id, 'output', outputOf],
    queryFn: () => api.output(outputOf),
    enabled: outputOf !== '',
    refetchInterval: 2000,
  })

  const act = useMutation({
    mutationFn: ({ action }: { id?: string; action: () => Promise<unknown> }) => action(),
    onError: (error, { id }) => {
      // The backend answers with the text as it reads now.
      const body = error instanceof ApiError ? (error.body as Partial<Confirm> | undefined) : undefined
      if (id && body?.text && body.folder) setConfirm({ id, folder: body.folder, text: body.text })
      else toast(error.message, 'danger')
    },
    onSettled: () => scripts.refetch(),
  })

  const data = scripts.data
  const runs = new Map(data?.runs.map((run) => [run.id, run]))
  // A command removed from the repository can still be running.
  const rows = [
    ...(data?.commands ?? []),
    ...(data?.runs ?? [])
      .filter((run) => !data?.commands.some((command) => command.id === run.id))
      .map((run) => ({ id: run.id, name: run.id.replace(/^dev:/, ''), source: '', command: run.command, text: '', approved: true })),
  ]
  const running = data?.runs.filter((run) => run.status === 'running').length ?? 0

  return (
    <OverviewDisclosureSection
      title="Commands"
      meta={running ? `${running} running` : undefined}
      open={open}
      onToggle={() => setOpen((value) => !value)}
    >
      {scripts.error ? <p role="alert" className="mt-2.5 text-[12px] text-ink-2">{scripts.error.message}</p> : null}
      {data?.warnings?.map((warning) => <p key={warning} className="mt-2.5 text-[12px] break-words text-danger">{warning}</p>)}
      {data && !rows.length ? <p className="mt-2.5 text-[12px] text-ink-3">No commands yet.</p> : null}
      <ul className="mt-1.5 flex flex-col gap-2">
        {rows.map((row) => {
          const run = runs.get(row.id)
          const isRunning = run?.status === 'running'
          return (
            <li key={row.id} className="min-w-0">
              <div className="flex items-center gap-2">
                <div className="min-w-0 flex-1" title={row.source ? `${row.command} (${row.source})` : row.command}>
                  <p className="truncate text-[13px] text-ink">{row.name}</p>
                  <p className="truncate font-mono text-[11px] text-ink-3">{row.command}</p>
                </div>
                {run ? (
                  <Button size="sm" variant="ghost" aria-expanded={outputOf === row.id} aria-label={`Output of ${row.name}`} onClick={() => setOutputOf(outputOf === row.id ? '' : row.id)}>
                    Output
                  </Button>
                ) : null}
                {isRunning ? (
                  <Button size="sm" variant="danger" aria-label={`Stop ${row.name}`} disabled={act.isPending} onClick={() => act.mutate({ action: () => api.stop(row.id) })}>
                    Stop
                  </Button>
                ) : (
                  <Button
                    size="sm"
                    variant="soft"
                    aria-label={`Run ${row.name}`}
                    disabled={act.isPending}
                    onClick={() => {
                      if (row.approved) {
                        setConfirm(null)
                        act.mutate({ id: row.id, action: () => api.start(row.id) })
                      } else setConfirm({ id: row.id, folder: data!.folder, text: row.text })
                    }}
                  >
                    Run
                  </Button>
                )}
              </div>
              {run ? <RunState run={run} onOpen={openPreview} /> : null}
              {outputOf === row.id ? <pre className={outputClass}>{output.data?.output || output.error?.message || 'No output yet.'}</pre> : null}
            </li>
          )
        })}
      </ul>
      {editing && data ? (
        <EditCommands
          saved={data.saved}
          busy={act.isPending}
          onCancel={() => setEditing(false)}
          onSave={(saved) => act.mutate({ action: () => api.save(saved).then(() => setEditing(false)) })}
        />
      ) : data ? (
        <Button size="sm" variant="ghost" className="mt-2" aria-label="Edit commands" onClick={() => setEditing(true)}>
          Edit
        </Button>
      ) : null}
      {confirm ? (
        <Modal
          open
          onClose={() => setConfirm(null)}
          title="Run this command?"
          description="It runs on the computer that hosts your threads. Approve it only if you trust it."
          footer={
            <>
              <Button variant="ghost" onClick={() => setConfirm(null)}>Cancel</Button>
              <Button
                variant="primary"
                disabled={act.isPending}
                onClick={() =>
                  act.mutate({
                    id: confirm.id,
                    action: async () => {
                      await api.approve(confirm.id, confirm.text)
                      await api.start(confirm.id)
                      setConfirm(null)
                    },
                  })
                }
              >
                Approve and run
              </Button>
            </>
          }
        >
          <pre className="rounded-control bg-surface-2 p-2 font-mono text-[12px] whitespace-pre-wrap break-all text-ink">{confirm.text}</pre>
          <p className="mt-2 text-[12px] break-all text-ink-3">In {confirm.folder}</p>
        </Modal>
      ) : null}
    </OverviewDisclosureSection>
  )
}

function RunState({ run, onOpen }: { run: ScriptRun; onOpen: ((url: string) => void) | null }) {
  if (run.status === 'failed') {
    return (
      <>
        <p className="mt-1 text-[12px] text-danger">Failed with exit code {run.exit_code}</p>
        {run.tail ? <pre className={outputClass}>{run.tail}</pre> : null}
      </>
    )
  }
  if (run.status !== 'running') {
    return <p className="mt-1 text-[12px] text-ink-3">{run.status === 'stopped' ? 'Stopped' : 'Finished'}</p>
  }
  return (
    <p className="mt-1 flex flex-wrap gap-x-2 text-[12px] text-ink-3">
      <span>Running since {new Date(run.started_at).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}</span>
      {run.addresses?.map((url) => (
        <a
          key={url}
          href={url}
          target="_blank"
          rel="noreferrer"
          className="link-line break-all text-ink"
          onClick={(event) => {
            if (!onOpen) return
            event.preventDefault()
            onOpen(url)
          }}
        >
          {url}
        </a>
      ))}
    </p>
  )
}

function EditCommands({ saved, busy, onSave, onCancel }: { saved: SavedCommands; busy: boolean; onSave: (saved: SavedCommands) => void; onCancel: () => void }) {
  const [setup, setSetup] = useState(saved.setup ?? '')
  const [dev, setDev] = useState(Object.entries(saved.dev ?? {}).map(([name, command]) => `${name} = ${command}`).join('\n'))
  const [invalid, setInvalid] = useState(false)
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const lines = dev.split('\n').map((line) => line.trim()).filter(Boolean)
    const pairs = lines.map((line) => /^([^=]+?)\s*=\s*(.+)$/.exec(line))
    if (pairs.some((pair) => !pair)) return setInvalid(true)
    onSave({ setup: setup.trim(), dev: Object.fromEntries(pairs.map((pair) => [pair![1], pair![2]])) })
  }
  return (
    <form onSubmit={submit} className="mt-3 flex flex-col gap-2">
      <label className="text-[12px] text-ink-2">
        Setup command
        <Input className="mt-1 font-mono" value={setup} onChange={(event) => setSetup(event.target.value)} />
      </label>
      <label className="text-[12px] text-ink-2">
        Dev commands, one per line as name = command
        <textarea
          rows={3}
          value={dev}
          aria-invalid={invalid}
          onChange={(event) => {
            setDev(event.target.value)
            setInvalid(false)
          }}
          className="mt-1 w-full rounded-control bg-bg px-3 py-2 font-mono text-[13px] text-ink ring-1 ring-border outline-none focus:ring-primary"
        />
      </label>
      {invalid ? <p role="alert" className="text-[12px] text-danger">Write each line as name = command.</p> : null}
      <div className="flex justify-end gap-2">
        <Button size="sm" variant="ghost" onClick={onCancel}>Cancel</Button>
        <Button size="sm" variant="soft" type="submit" disabled={busy}>Save</Button>
      </div>
    </form>
  )
}
