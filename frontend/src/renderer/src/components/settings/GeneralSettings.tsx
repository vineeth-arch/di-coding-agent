import { useEffect, useState } from 'react'
import { Switch } from '@/components/ui/Switch'
import { isMacDesktop } from '@/lib/clientRuntime'
import { useTelemetryEnabled } from '@/lib/telemetry/useTelemetryEnabled'
import { SettingsCard, SettingsHeader, SettingsRow } from '@/components/settings/SettingsCard'
import { useExperimentalFeaturesEnabled } from './sections'

// Reads the setting, or changes it when given a value. Exposed by the desktop preload script.
type HoldToQuit = (enabled?: boolean) => Promise<boolean>

function HoldToQuitRow() {
  const holdToQuit = (globalThis.window as { jaz?: { holdToQuit?: HoldToQuit } } | undefined)?.jaz?.holdToQuit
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
  const [experimentalEnabled, setExperimentalEnabled] = useExperimentalFeaturesEnabled()

  return (
    <section>
      <SettingsHeader title="General" />
      <SettingsCard className="mt-4">
        <SettingsRow
          title="Enable experimental features"
          description="Shows experimental sections in release builds. Development builds always show them."
        >
          <Switch
            checked={experimentalEnabled}
            onChange={setExperimentalEnabled}
            aria-label="Enable experimental features"
          />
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
