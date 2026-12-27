import { RouterProvider, type RegisteredRouter } from '@tanstack/react-router'
import { useLayoutEffect, useState } from 'react'
import { BrowserWorkspace } from '@/components/browser/BrowserWorkspace'
import { BackendTransition } from '@/components/connection/BackendTransition'
import { Horizon, HorizonStatus, bootEntrance } from '@/components/launch/Horizon'
import { LaunchScreen } from '@/components/launch/LaunchScreen'
import { OnboardingGate } from '@/components/onboarding/OnboardingGate'
import { SpendAlertWatcher } from '@/components/studio/SpendAlertWatcher'
import { SidePanelStateProvider } from '@/components/session/SidePanelState'
import { BackendBanner } from '@/components/status/BackendBanner'
import { apiRequestRevision } from '@/lib/api/client'
import { AssistantTriggers } from '@/lib/assistant/AssistantTriggers'
import { clientRuntime } from '@/lib/clientRuntime'
import { useCloudAccount } from '@/lib/cloudAccount'
import { retryBackend, useBackendChange, useConnection } from '@/lib/connection'
import { devPreview } from '@/lib/devPreview'
import { useLocalEvents } from '@/lib/hooks/useLocalEvents'
import { useBotEvents } from '@/lib/hooks/useBotEvents'
import { setOutboxScope } from '@/lib/outbox'
import { mountWorkspaceRoutes, workspaceRouteScope, type WorkspaceRouteScope } from '@/lib/workspaceNavigation'

// The app renders while connected — and stays mounted through transient
// losses ('reconnecting', banner over live UI) so drafts and streams survive
// a blip. Only a sustained outage hands the window to the launch screen.
export function App({ router }: { router: RegisteredRouter }) {
  const connection = useConnection()
  const { status } = connection
  const workspace = workspaceRouteScope(connection, useCloudAccount())
  // Not the cloud account: it may not load offline, which would hide unsent messages.
  const outboxScope = workspace && JSON.stringify([connection.url, connection.user?.id])
  useLayoutEffect(() => {
    if (outboxScope) setOutboxScope(outboxScope)
  }, [outboxScope])
  const main = clientRuntime.windowKind === 'main'
  useBotEvents()
  useLocalEvents()
  useBackendChange(() => {
    if (!main && clientRuntime.windowKind !== 'launcher') router.history.push('/')
  })

  const connected = devPreview('launch') === null && (status === 'connected' || status === 'reconnecting')
  // Agents keep browsing through an outage, so their browsers and panels
  // outlive the launch screen; only a backend switch clears them.
  return (
    <AssistantTriggers>
      {/* plays over everything whenever the backend changes */}
      <BackendTransition />
      {/* the launch stage stays up until neither launch nor setup needs it */}
      <Horizon entrance={bootEntrance}>
        <BrowserWorkspace>
          <SidePanelStateProvider>
            {connected ? (
              <>
                {main ? (
                  <OnboardingGate>
                    {workspace
                      ? <WorkspaceRouter key={JSON.stringify([workspace.owner, apiRequestRevision()])} router={router} scope={workspace} />
                      : <HorizonStatus>Opening Design Insaeit Agentic OS…</HorizonStatus>}
                  </OnboardingGate>
                ) : <RouterProvider router={router} />}
                {main && <SpendAlertWatcher />}
              </>
            ) : (
              <LaunchScreen />
            )}
            <BackendBanner connection={connection} onRetry={() => void retryBackend()} onOpenLogs={clientRuntime.openLogs} />
          </SidePanelStateProvider>
        </BrowserWorkspace>
      </Horizon>
    </AssistantTriggers>
  )
}

function WorkspaceRouter({ router, scope: { owner, storageKey } }: { router: RegisteredRouter; scope: WorkspaceRouteScope }) {
  const [ready, setReady] = useState(false)
  useLayoutEffect(
    () => mountWorkspaceRoutes(router, { owner, storageKey }, localStorage, () => setReady(true)),
    [router, owner, storageKey],
  )
  return ready ? <RouterProvider router={router} /> : <HorizonStatus>Opening Design Insaeit Agentic OS…</HorizonStatus>
}
