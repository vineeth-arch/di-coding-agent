import { useState } from 'react'
import { Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import {
  addHook, addRule, type ConfigFileBridge, getDefaultMode, HOOK_EVENTS, listHooks, listRules, moveRule,
  PERMISSION_MODES, type RuleList, RULE_LISTS, removeHook, removeRule, setDefaultMode, settingsPath,
  type SettingsScope, validateRule,
} from './configFiles'
import { FileGate, Notice, Row, ScopePicker, selectClass } from './shared'
import { useSettingsFile } from './useConfigFile'

type Paths = { configDir: string; projectDir: string | null }

export function HooksPanel({ bridge, paths }: { bridge: ConfigFileBridge; paths: Paths }) {
  const [scope, setScope] = useState<SettingsScope>('user')
  const path = settingsPath(scope, paths.configDir, paths.projectDir)
  const { state, update, busy } = useSettingsFile(bridge, path)
  const [event, setEvent] = useState<string>('PreToolUse')
  const [matcher, setMatcher] = useState('')
  const [command, setCommand] = useState('')
  const [error, setError] = useState<string | null>(null)

  const run = async (fn: Parameters<typeof update>[0]) => {
    const err = await update(fn)
    setError(err)
    return err
  }

  return (
    <div className="space-y-3">
      <ScopePicker id="hooks-scope" value={scope} onChange={setScope} hasProject={!!paths.projectDir} />
      <Notice>{path}</Notice>
      <FileGate state={state}>
        {({ settings }) => {
          const hooks = listHooks(settings)
          return (
            <>
              {hooks.length === 0 ? (
                <Notice>No hooks in this file.</Notice>
              ) : (
                <ul className="rounded-card bg-surface">
                  {hooks.map((h) => (
                    <Row key={`${h.event}:${h.groupIndex}:${h.hookIndex}`}>
                      <div className="min-w-0 grow">
                        <p className="text-[13px] font-medium text-ink">
                          {h.event}
                          {h.matcher ? <span className="font-normal text-ink-3">{`  ${h.matcher}`}</span> : null}
                        </p>
                        <p className="truncate font-mono text-[12px] text-ink-2" title={h.command}>{h.command}</p>
                      </div>
                      <IconButton variant="danger" aria-label="Remove hook" disabled={busy} onClick={() => run((s) => removeHook(s, h))}>
                        <Trash2 size={14} />
                      </IconButton>
                    </Row>
                  ))}
                </ul>
              )}
              <form
                className="flex flex-wrap items-center gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (!command.trim()) return setError('Enter a command.')
                  void run((s) => addHook(s, { event, matcher, command })).then((err) => { if (!err) setCommand('') })
                }}
              >
                <select aria-label="Event" className={selectClass} value={event} onChange={(e) => setEvent(e.target.value)}>
                  {HOOK_EVENTS.map((ev) => <option key={ev}>{ev}</option>)}
                </select>
                <Input aria-label="Matcher" className="w-32" placeholder="Matcher (Bash)" value={matcher} onChange={(e) => setMatcher(e.target.value)} />
                <Input aria-label="Command" className="min-w-48 flex-1 font-mono" placeholder="Shell command" value={command} onChange={(e) => setCommand(e.target.value)} />
                <Button type="submit" variant="soft" disabled={busy}>Add hook</Button>
              </form>
            </>
          )
        }}
      </FileGate>
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>
  )
}

export function PermissionsPanel({ bridge, paths }: { bridge: ConfigFileBridge; paths: Paths }) {
  const [scope, setScope] = useState<SettingsScope>('user')
  const path = settingsPath(scope, paths.configDir, paths.projectDir)
  const { state, update, busy } = useSettingsFile(bridge, path)
  const [list, setList] = useState<RuleList>('allow')
  const [rule, setRule] = useState('')
  const [error, setError] = useState<string | null>(null)

  const run = async (fn: Parameters<typeof update>[0]) => {
    const err = await update(fn)
    setError(err)
    return err
  }

  return (
    <div className="space-y-3">
      <ScopePicker id="perm-scope" value={scope} onChange={setScope} hasProject={!!paths.projectDir} />
      <Notice>{path}</Notice>
      <FileGate state={state}>
        {({ settings }) => (
          <>
            <label className="flex items-center gap-2 text-[13px] text-ink-2">
              Default mode
              <select
                className={selectClass}
                value={getDefaultMode(settings)}
                disabled={busy}
                onChange={(e) => void run((s) => setDefaultMode(s, e.target.value))}
              >
                {PERMISSION_MODES.map((m) => <option key={m}>{m}</option>)}
              </select>
            </label>
            {RULE_LISTS.map((l) => {
              const rules = listRules(settings, l)
              return (
                <section key={l}>
                  <h3 className="mb-1 text-[12px] font-medium tracking-wide text-ink-3 uppercase">{l}</h3>
                  {rules.length === 0 ? (
                    <Notice>None.</Notice>
                  ) : (
                    <ul className="rounded-card bg-surface">
                      {rules.map((r) => (
                        <Row key={r}>
                          <span className="min-w-0 grow truncate font-mono text-[12px] text-ink" title={r}>{r}</span>
                          <select
                            aria-label={`Move ${r}`}
                            className={selectClass}
                            value={l}
                            disabled={busy}
                            onChange={(e) => void run((s) => moveRule(s, l, e.target.value as RuleList, r))}
                          >
                            {RULE_LISTS.map((x) => <option key={x}>{x}</option>)}
                          </select>
                          <IconButton variant="danger" aria-label="Remove rule" disabled={busy} onClick={() => run((s) => removeRule(s, l, r))}>
                            <Trash2 size={14} />
                          </IconButton>
                        </Row>
                      ))}
                    </ul>
                  )}
                </section>
              )
            })}
            <form
              className="flex flex-wrap items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                const problem = validateRule(rule)
                if (problem) return setError(problem)
                void run((s) => addRule(s, list, rule)).then((err) => { if (!err) setRule('') })
              }}
            >
              <select aria-label="List" className={selectClass} value={list} onChange={(e) => setList(e.target.value as RuleList)}>
                {RULE_LISTS.map((x) => <option key={x}>{x}</option>)}
              </select>
              <Input aria-label="Rule" className="min-w-48 flex-1 font-mono" placeholder="Bash(npm run test:*)" value={rule} onChange={(e) => setRule(e.target.value)} />
              <Button type="submit" variant="soft" disabled={busy}>Add rule</Button>
            </form>
          </>
        )}
      </FileGate>
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>
  )
}
