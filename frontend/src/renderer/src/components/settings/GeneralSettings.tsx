import { useEffect, useState } from 'react'
import { Switch } from '@/components/ui/Switch'
import { isMacDesktop } from '@/lib/clientRuntime'
import { useTelemetryEnabled } from '@/lib/telemetry/useTelemetryEnabled'
import { SettingsCard, SettingsHeader, SettingsRow } from '@/components/settings/SettingsCard'
import { useShowAdvancedPages } from './sections'

function HoldToQuitRow() {
  const holdToQuit = globalThis.window?.jaz?.holdToQuit
  const [enabled, setEnabled] = useState(true)
  useEffect(() => {
    void holdToQuit?.().then(setEnabled)
  }, [holdToQuit])

  if (!isMacDesktop || !holdToQuit) return null
  return (
    <SettingsRow title="Hold ⌘Q to quit" description="A quick tap of ⌘Q shows a hint instead of quitting.">
      <Switch
        checked={enabled}
        onChange={(value) => void holdToQuit(value).then(setEnabled)}
        aria-label="Hold ⌘Q to quit"
      />
    </SettingsRow>
  )
}

export function GeneralSettings() {
  const [telemetryEnabled, setTelemetryEnabled] = useTelemetryEnabled()
  const [advanced, setAdvanced] = useShowAdvancedPages()

  return (
    <section>
      <SettingsHeader title="General" />
      <SettingsCard className="mt-4">
        <SettingsRow
          title="Show advanced pages"
          description="Lists rarely used tools: recovery, developer studio, raw registry actions and task-based routing."
        >
          <Switch checked={advanced} onChange={setAdvanced} aria-label="Show advanced pages" />
        </SettingsRow>
        <SettingsRow
          title="Share telemetry"
          description="Sends coarse action metadata only. No prompts, transcripts, paths, file names, recordings, or page tracking."
        >
          <Switch checked={telemetryEnabled} onChange={setTelemetryEnabled} aria-label="Share telemetry" />
        </SettingsRow>
        <HoldToQuitRow />
      </SettingsCard>
    </section>
  )
}
