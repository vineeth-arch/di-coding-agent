import { useCallback, useEffect, useState } from 'react'
import { type ConfigFileBridge, type JSONObject, parseSettings, serializeSettings } from './configFiles'

export type FileState =
  | { status: 'loading' }
  | { status: 'missing-path' }
  | { status: 'error'; message: string }
  | { status: 'ready'; settings: JSONObject }

/**
 * Loads a settings JSON file and exposes `update`, which re-reads the file
 * right before writing so edits made elsewhere (e.g. by Claude Code in a
 * terminal) are merged rather than overwritten. A file that does not parse is
 * reported and never written.
 */
export function useSettingsFile(bridge: ConfigFileBridge, path: string | null) {
  const [state, setState] = useState<FileState>({ status: 'loading' })
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    if (!path) return setState({ status: 'missing-path' })
    try {
      const parsed = parseSettings(await bridge.readText(path))
      setState(parsed.ok ? { status: 'ready', settings: parsed.value } : { status: 'error', message: parsed.error })
    } catch (err) {
      setState({ status: 'error', message: err instanceof Error ? err.message : 'Could not read file.' })
    }
  }, [bridge, path])

  useEffect(() => {
    setState({ status: 'loading' })
    void load()
  }, [load])

  const update = useCallback(
    async (fn: (s: JSONObject) => JSONObject): Promise<string | null> => {
      if (!path) return 'No project is open.'
      setBusy(true)
      try {
        const parsed = parseSettings(await bridge.readText(path))
        if (!parsed.ok) return `${path} is not valid JSON (${parsed.error}). Fix it before editing here.`
        const next = fn(parsed.value)
        if (next !== parsed.value) await bridge.writeText(path, serializeSettings(next))
        setState({ status: 'ready', settings: next })
        return null
      } catch (err) {
        return err instanceof Error ? err.message : 'Could not write file.'
      } finally {
        setBusy(false)
      }
    },
    [bridge, path],
  )

  return { state, update, busy, reload: load }
}
