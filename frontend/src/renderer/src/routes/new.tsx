import type { CloudGitRepoSpec } from '@/lib/api/cloudThreadRepos'
import { createFileRoute, useLocation, useNavigate } from '@tanstack/react-router'
import { Columns2 } from 'lucide-react'
import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { ThreadRepoPicker } from '@/components/cloud/GitHubRepoPicker'
import { choiceOf, ComparePicker, type Pick } from '@/components/compare/ComparePicker'
import { duplicatePairs } from '@/components/compare/model'
import { startComparison } from '@/components/compare/start'
import { EnvironmentUserSecretsDialog } from '@/components/environments/EnvironmentUserSecrets'
import { useThreadEnvironment } from '@/components/environments/useThreadEnvironment'
import { ExecutionLocationPicker, type ExecutionLocation } from '@/components/home/ExecutionLocationPicker'
import { NewSessionHome } from '@/components/home/NewSessionHome'
import { NewThreadOptions } from '@/components/home/NewThreadOptions'
import { ThreadModeSwitch } from '@/components/home/ThreadModeSwitch'
import { ProjectPicker } from '@/components/home/ProjectPicker'
import { useMachineAccess } from '@/components/home/useMachineAccess'
import { useProjectWorktree } from '@/components/home/useProjectWorktree'
import { CloudSpendBanner } from '@/components/session/CloudSpendBanner'
import { deleteAttachmentDraft, saveAttachmentDraft } from '@/components/session/composerAttachmentDraftStore'
import { fileAttachment } from '@/components/session/composerAttachmentTypes'
import { fromWire } from '@/components/session/draftWire'
import { storedOpeningAttempt } from '@/components/session/openingAttempt'
import { hasSecret } from '@/components/session/secrets'
import { appendToDraft, discardDraft, useComposerDraft } from '@/components/session/useComposerDraft'
import { AgentModelControls, useNewThreadControls, useNewThreadVoice } from '@/components/session/useNewThreadControls'
import { FastModeOption, PureModeOption, SupervisedOption } from '@/components/session/NativeModelOptions'
import { SwitchRow } from '@/components/ui/Switch'
import { useToast } from '@/components/ui/toast'
import { missingEnvironmentSecrets, type EnvironmentUserSecret } from '@/lib/api/cloudEnvironments'
import { useCloudMachinesQuery } from '@/lib/hooks/useCloudCatalogQueries'
import { isSpendCapError } from '@/lib/api/cloudUsage'
import { isMachineBridgeUnavailable, machineBridgeQuery } from '@/lib/api/machineBridge'
import { projectsQuery } from '@/lib/api/projects'
import { createSession } from '@/lib/api/sessions'
import { acpAgentSupportsGoal } from '@/lib/agentRuntimes'
import { isCloudViewerRole, useCloudCatalogScope, useCloudSession, useIsCloudOnly } from '@/lib/cloudSession'
import { isLocalBackendUrl, useConnection } from '@/lib/connection'
import { useIsMobile } from '@/lib/hooks/useIsMobile'
import { modelSuggestionLabel } from '@/lib/models'
import { NEW_SESSION_DRAFT_KEY, type NewThreadPrompt } from '@/lib/newSessionConfig'
import { defaultFolder } from '@/lib/projectFolders'
import { invalidateSessionLists } from '@/lib/query/invalidate'
import type { SendMessageOptions } from '@/lib/sendMessage'
import { useGlobalVoice } from '@/lib/voice/VoiceProvider'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { submitNewSession } from '@/routes/-newSessionSubmission'

type NewSearch = {
  space?: string
  environment?: string
}

declare module '@tanstack/history' {
  interface HistoryState {
    startVoice?: boolean
  }
}

export const Route = createFileRoute('/new')({
  validateSearch: (search): NewSearch => ({
    ...(typeof search.space === 'string' && search.space.trim() ? { space: search.space.trim() } : {}),
    ...(typeof search.environment === 'string' ? { environment: search.environment } : {}),
  }),
  component: NewSessionPage,
})

// Welcome mode (agent-council pattern): heading + composer centered as one
// group in the middle of the page; the conversation view takes over once the
// first message is on its way.
function NewSessionPage() {
  const scope = useCloudCatalogScope()
  return <NewSession key={scope.account} scope={scope} />
}

function NewSession({ scope }: { scope: ReturnType<typeof useCloudCatalogScope> }) {
  const voice = useGlobalVoice()
  const cloud = useCloudSession()
  const cloudOnly = useIsCloudOnly()
  const isViewer = cloud.active && isCloudViewerRole(cloud.user?.role)
  const connection = useConnection()
  const canRunHere = !cloudOnly && !isViewer && isLocalBackendUrl(connection.url)
  const navigate = useNavigate()
  const search = Route.useSearch()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [creating, setCreating] = useState(false)
  const [missingSecrets, setMissingSecrets] = useState<{ id: string; slots: EnvironmentUserSecret[] }>()
  const [spendCapError, setSpendCapError] = useState<string | null>(null)
  const [spaceId, setSpaceId] = useState(() => search.space ?? '')
  const [repos, setRepos] = useState<CloudGitRepoSpec[]>([])

  const [execution, setExecution] = useState<{ location: ExecutionLocation; environmentId?: string }>()
  const localDevice = useQuery({ ...machineBridgeQuery(scope), enabled: cloud.active && canRunHere })
  const connectedMachines = useQuery({
    ...useCloudMachinesQuery(),
    enabled: cloud.active && !isViewer,
  })
  const owner = cloud.user?.id
  const localDeviceID = canRunHere ? localDevice.data?.device_id : ''
  const deviceIdentityKnown = localDeviceID !== undefined || isMachineBridgeUnavailable(localDevice.error)
  const machines = owner && !isViewer && deviceIdentityKnown
    ? (connectedMachines.data ?? []).filter((machine) =>
        machine.online && machine.user_id === owner && machine.device_id !== localDeviceID,
      )
    : []
  const selection = execution?.location
  const defaultLocation = cloud.active || cloudOnly ? 'cloud' : 'local'
  const effectiveLocation = cloud.active && canRunHere && selection ? selection : defaultLocation
  const targetIsCloud = effectiveLocation === 'cloud'

  const voiceAvailable = useNewThreadVoice()
  const projects = useQuery(projectsQuery)
  const selectedProject = spaceId ? projects.data?.find((item) => item.id === spaceId) : undefined
  const controls = useNewThreadControls({ preset: selectedProject?.default_model })
  const incomingPrompt = useLocation({ select: (loc) => loc.state.newThreadPrompt })
  const draftKey = controls.isCloudTarget ? `${NEW_SESSION_DRAFT_KEY}:${scope.account}` : NEW_SESSION_DRAFT_KEY
  const { setDraft, currentDraft } = useComposerDraft({ storageKey: draftKey, storage: 'local' })
  const { runtimeAvailable, runtime } = controls
  // Canvas threads show a board instead of a transcript; fixed at creation.
  const [canvas, setCanvas] = useState(false)
  const [pureMode, setPureMode] = useState(false)
  const [supervised, setSupervised] = useState(false)
  const pureAvailable = !cloud.active && !targetIsCloud && runtime === 'claude'
  // The backend places a project's chats in its folders; the default folder here
  // roots file mentions and, for a Cloud model on this machine, needs a grant.
  const { path, worktree, control: worktreeControl } = useProjectWorktree(!cloud.active && !targetIsCloud ? spaceId : '', creating)
  const needsBridge = cloud.active && !targetIsCloud
  const executionDirectory = needsBridge
    ? defaultFolder(selectedProject?.local_folders ?? [], localDeviceID)?.path ?? ''
    : path
  const access = useMachineAccess(scope, needsBridge ? localDevice : undefined, spaceId && !selectedProject ? undefined : executionDirectory)

  useEffect(() => {
    setRepos([])
    setSpaceId(search.space ?? '')
  }, [search.space])

  // Comparing needs a local Git folder, since each model gets its own worktree.
  // Not with Supervised or Pure mode on: the other agents cannot honour them.
  const canCompare = !cloud.active && !targetIsCloud && !canvas && Boolean(worktreeControl) &&
    !(pureAvailable && (supervised || pureMode))
  const [compare, setCompare] = useState(false)
  const [compareCount, setCompareCount] = useState(2)
  const comparing = compare && canCompare
  const picks = useRef<Pick[]>([])
  const onPick = useCallback((index: number, pick: Pick) => { picks.current[index] = pick }, [])

  const canStart = !access || Boolean(access.execution)
  const { environment, choices: environmentChoices, modal: environmentsModal } = useThreadEnvironment(
    cloud.active && !isViewer && cloud.capabilities.cloud_environments === true,
    execution?.environmentId ?? search.environment,
    selectedProject,
  )

  const openingAttempt = useMemo(() => storedOpeningAttempt(draftKey), [draftKey])
  const discardSentDraft = () => {
    discardDraft(draftKey, 'local')
    void deleteAttachmentDraft(draftKey, 'local')
  }
  const startComparing = async (text: string, options: SendMessageOptions) => {
    const chosen = picks.current.slice(0, compareCount)
    if (chosen.length < compareCount || chosen.some((pick) => !pick.ready)) {
      toast('A chosen model is not ready yet. Try again in a moment.', 'danger')
      return
    }
    const choices = chosen.map((pick) => choiceOf(pick.config))
    if (duplicatePairs(choices)) {
      toast('Choose a different model for each.', 'danger')
      return
    }
    setCreating(true)
    try {
      const { id, started, settled } = await startComparison({
        draftKey,
        directory: path,
        choices,
        submission: {
          inputs: chosen.map((pick) => ({ ...pick.config, worktree: true, space_id: spaceId })),
          text,
          options,
          files: options.files?.length ?? 0,
        },
      })
      // The message stays in the box until a model has it.
      void started.then((any) => { if (any) discardSentDraft() })
      void settled.then(() => invalidateSessionLists(queryClient))
      await navigate({ to: '/compare/$compareId', params: { compareId: id } })
    } catch (error) {
      toast(`Couldn't compare: ${(error as Error).message}`, 'danger')
      setCreating(false)
    }
  }
  const handleStart = async (text?: string, options: SendMessageOptions = {}, fromApp = false) => {
    if (isViewer) {
      toast('Viewers have read-only access in this workspace.', 'danger')
      return
    }
    if (text === undefined && voice.sessionId && voice.phase !== 'off') {
      await navigate({ to: '/sessions/$sessionId', params: { sessionId: voice.sessionId } })
      return
    }
    if (!runtimeAvailable) {
      toast(
        controls.isCloudTarget
          ? 'No cloud models are configured for your workspace.'
          : 'Connect an agent in Settings before starting a session.',
        'danger',
      )
      return
    }
    if (!canStart) {
      toast('Check the project workspace before starting a chat.', 'danger')
      return
    }
    if (comparing && text !== undefined && !fromApp) {
      await startComparing(text, options)
      return
    }
    if (controls.reasoningBlocked) {
      toast(controls.reasoningStatus === 'error'
        ? 'Model capabilities are unavailable. Try again in a moment.'
        : 'Model capabilities are still loading. Try again in a moment.', 'danger')
      return
    }
    setCreating(true)
    setSpendCapError(null)
    try {
      const input = {
        ...controls.sessionConfig(),
        worktree,
        ...(!cloud.active && canvas ? { artifact_surface: 'canvas' as const } : {}),
        ...(pureAvailable && pureMode ? { pure_mode: true } : {}),
        ...(pureAvailable && supervised ? { supervised: true } : {}),
        ...(spaceId ? { space_id: spaceId } : {}),
        ...(cloud.active ? {
          environment_id: targetIsCloud ? environment.requestId : undefined,
          git_repos: targetIsCloud && environment.picksRepos && repos.length ? repos : undefined,
          ...access?.execution,
        } : {}),
      }
      if (text === undefined) {
        const session = await createSession(input)
        invalidateSessionLists(queryClient, { session: session.id })
        await navigate({
          to: '/sessions/$sessionId',
          params: { sessionId: session.id },
          state: { startVoice: true },
        })
        return
      }
      await submitNewSession(
        input,
        text,
        options,
        (initialSessionPrompt) => {
          const sessionId = initialSessionPrompt.sessionId
          // A prompt from outside is only in the box if the box was empty.
          if (!fromApp || currentDraft().text === text) discardSentDraft()
          invalidateSessionLists(queryClient, { session: sessionId })
          void navigate({
            to: '/sessions/$sessionId',
            params: { sessionId },
            replace: fromApp,
            state: { initialSessionPrompt },
          })
        },
        openingAttempt,
      )
    } catch (error) {
      const missing = missingEnvironmentSecrets(error)
      if (missing) {
        setMissingSecrets(missing)
        setCreating(false)
        return
      }
      if (isSpendCapError(error)) {
        setSpendCapError((error as Error).message || 'Monthly spend cap reached.')
      }
      toast(`Couldn't start a session: ${(error as Error).message}`, 'danger')
      setCreating(false)
    }
  }

  const handledPrompt = useRef<NewThreadPrompt>(undefined)
  const consumePrompt = useEffectEvent((prompt: NewThreadPrompt) => {
    if (handledPrompt.current === prompt) return
    handledPrompt.current = prompt
    void navigate({ replace: true, search: true, state: (previous) => ({ ...previous, newThreadPrompt: undefined }) })
    const send = prompt.mode === 'send' && !isViewer
    // A prompt with a key waits in the box, where sending it asks first.
    const secret = hasSecret(prompt.text)
    const boxed = !send || secret || !currentDraft().text
    if (secret) appendToDraft(draftKey, prompt.text, 'local')
    else if (boxed) setDraft(fromWire(prompt.text))
    if (boxed && prompt.files?.length) void saveAttachmentDraft(draftKey, 'local', prompt.files.map(fileAttachment)).catch(() => {})
    if (send && !secret) void handleStart(prompt.text, { files: prompt.files }, true)
  })
  useEffect(() => {
    if (!incomingPrompt) return
    if (incomingPrompt.mode === 'send' && (!controls.ready || !canStart || (search.space !== undefined && search.space !== spaceId))) return
    consumePrompt(incomingPrompt)
  }, [incomingPrompt, controls.ready, canStart, search.space, spaceId])

  // Phone: the controls live in a header dropdown, which sits above the
  // composer, so their own popovers open downward.
  const isMobile = useIsMobile()
  const controlPlacement = isMobile ? 'below' : 'above'
  const modelLabel =
    controls.model === '' ? controls.activeAgentLabel : modelSuggestionLabel(controls.modelSuggestions, controls.model)
  const optionsTitle = controls.showModelPicker
    ? modelLabel
    : controls.showAgentPicker
      ? controls.activeAgentLabel
      : 'Options'
  const optionsSubtitle = [
    targetIsCloud ? 'Cloud' : '',
    controls.showModelPicker ? controls.effort : '',
    selectedProject?.name,
  ]
    .filter(Boolean)
    .join(' · ')

  const agentControls = <AgentModelControls controls={controls} placement={controlPlacement} disabled={creating || isViewer} />
  // The thread's setup sits on a shelf above the composer: where it runs, and
  // whether it is a chat or a canvas.
  const setupControls = (
    <>
      {cloud.active && (
        <ExecutionLocationPicker
          location={effectiveLocation}
          localAvailable={canRunHere}
          machines={machines}
          environments={environmentChoices}
          onChange={(location, environmentId) => setExecution({ location, environmentId: environmentId ?? execution?.environmentId })}
          placement={controlPlacement}
          disabled={creating || isViewer}
        />
      )}
      {controls.showProjectPicker ? (
        <ProjectPicker
          value={spaceId}
          projects={(projects.data ?? []).filter((item) => item.role !== 'viewer')}
          placement={controlPlacement}
          disabled={creating || isViewer}
          onChange={(next) => {
            setSpaceId(next)
            setRepos([])
          }}
        />
      ) : null}
      {targetIsCloud ? (
        <>
          {environment.picksRepos ? (
            <ThreadRepoPicker
              value={repos}
              placement={controlPlacement}
              disabled={creating || isViewer}
              includePersonal
              onChange={setRepos}
            />
          ) : null}
          <span className="flex-1" />
        </>
      ) : (
        <>
          {comparing ? null : worktreeControl}
          {canCompare ? (
            <SwitchRow
              inline
              icon={<Columns2 size={13} className="shrink-0" />}
              label="Compare models"
              title="Send the same message to 2 or 3 models, each in its own worktree"
              checked={compare}
              disabled={creating || isViewer}
              onChange={setCompare}
            />
          ) : null}
          <span className="flex-1" />
          {!cloud.active && <ThreadModeSwitch canvas={canvas} onChange={setCanvas} disabled={creating} />}
        </>
      )}
    </>
  )

  return (
    <>
      {isMobile ? (
        <NewThreadOptions title={optionsTitle} subtitle={optionsSubtitle || undefined}>
          {comparing ? null : agentControls}
          {setupControls}
        </NewThreadOptions>
      ) : null}
      {environmentsModal}
      {missingSecrets ? (
        <EnvironmentUserSecretsDialog workspaceID={scope.workspaceID} id={missingSecrets.id} slots={missingSecrets.slots} onClose={() => setMissingSecrets(undefined)} />
      ) : null}
      <NewSessionHome
        creating={creating}
        disabled={isViewer || !runtimeAvailable || !canStart}
        placeholder={isViewer ? 'Viewers cannot start new chats' : undefined}
        notice={access?.notice}
        goalAvailable={!cloud.active && !comparing && acpAgentSupportsGoal(runtime)}
        leftSlot={isMobile || comparing ? null : agentControls}
        shelf={isMobile ? null : setupControls}
        banner={controls.isCloudTarget ? <CloudSpendBanner capError={spendCapError} onClearError={() => setSpendCapError(null)} />
          : comparing ? <ComparePicker count={compareCount} onCount={setCompareCount} disabled={creating || isViewer} onPick={onPick} /> : null}
        canvas={!cloud.active && canvas}
        optionsSlot={!comparing && (controls.fastMode || pureAvailable) ? <>
          {controls.fastMode ? <FastModeOption {...controls.fastMode} disabled={creating || isViewer} /> : null}
          {pureAvailable ? <PureModeOption checked={pureMode} onChange={setPureMode} disabled={creating || isViewer} /> : null}
          {pureAvailable ? <SupervisedOption checked={supervised} onChange={setSupervised} disabled={creating || isViewer} /> : null}
        </> : null}
        draftStorageKey={draftKey}
        // Tokens freeze their absolute expansion at insert time, so re-picking
        // the project after tagging keeps old tags valid rather than rebasing
        // them.
        fileRoot={cloud.active && !executionDirectory ? undefined : executionDirectory}
        onSend={(text, options) => handleStart(text, options)}
        onVoice={!isViewer && !comparing && voiceAvailable ? () => void handleStart() : undefined}
      />
    </>
  )
}
