import { useCallback, useEffect, useRef, useState } from 'react'
import { createRequestGuard, createSerialQueue } from './concurrency'
import { type ConfigFileBridge, type JSONObject, parseSettings, serializeSettings } from './configFiles'

export type FileState =
  | { status: 'loading' }
  | { status: 'missing-path' }
  | { status: 'error'; message: string }
  | { status: 'ready'; settings: JSONObject }

/**
 * Loads a settings JSON file and exposes `update`. Updates run one at a time
 * and each re-reads the file right before writing, so edits made elsewhere
 * (e.g. Claude Code in a terminal) are merged. A file that does not parse is
 * reported and never written. Results for a path that is no longer shown are
 * dropped.
 */
export function useSettingsFile(bridge: ConfigFileBridge, path: string | null) {
  const [state, setState] = useState<FileState>({ status: 'loading' })
  const [pending, setPending] = useState(0)
  const guard = useRef(createRequestGuard())
  const queue = useRef(createSerialQueue())
  const pathRef = useRef(path)
  pathRef.current = path

  const load = useCallback(async () => {
    const id = guard.current.next()
    if (!path) return setState({ status: 'missing-path' })
    try {
      const parsed = parseSettings(await bridge.readText(path))
      if (!guard.current.isCurrent(id)) return
      setState(parsed.ok ? { status: 'ready', settings: parsed.value } : { status: 'error', message: parsed.error })
    } catch (err) {
      if (!guard.current.isCurrent(id)) return
      setState({ status: 'error', message: err instanceof Error ? err.message : 'Could not read file.' })
    }
  }, [bridge, path])

  useEffect(() => {
    setState({ status: 'loading' })
    void load()
  }, [load])

  const update = useCallback(
    (fn: (s: JSONObject) => JSONObject): Promise<string | null> => {
      if (!path) return Promise.resolve('No project is open.')
      setPending((n) => n + 1)
      return queue.current
        .run(async () => {
          try {
            const parsed = parseSettings(await bridge.readText(path))
            if (!parsed.ok) return `${path} is not valid JSON (${parsed.error}). Fix it before editing here.`
            const next = fn(parsed.value)
            if (next !== parsed.value) await bridge.writeText(path, serializeSettings(next))
            guard.current.next() // drop any older load still in flight
            if (pathRef.current === path) setState({ status: 'ready', settings: next })
            return null
          } catch (err) {
            void load() // the file may have changed under us; show what is really there
            return err instanceof Error ? err.message : 'Could not write file.'
          }
        })
        .finally(() => setPending((n) => n - 1))
    },
    [bridge, path, load],
  )

  return { state, update, busy: pending > 0, reload: load }
}
