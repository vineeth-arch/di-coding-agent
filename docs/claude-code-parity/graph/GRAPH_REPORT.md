# Graph Report - src  (2026-12-27)

## Corpus Check
- 266 files · ~155,604 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 2458 nodes · 5115 edges · 182 communities (155 shown, 27 thin omitted)
- Extraction: 88% EXTRACTED · 12% INFERRED · 0% AMBIGUOUS · INFERRED: 603 edges (avg confidence: 0.79)
- Token cost: 0 input · 0 output

## Community Hubs (Navigation)
- eventView
- usage.go
- .applyJobUpdate
- AgentConfig
- firstNonEmpty
- PreviewPanel.tsx
- runAntigravityWizard
- toolcontent.go
- MessageMarkdown.tsx
- auth_profile.go
- ActivityBlock.tsx
- acpTranscriptBuffer
- mcp_servers.go
- CanonicalAgentName
- MCPTools
- .toolCallSubagent
- process.go
- Transcript.tsx
- Manager
- .delete
- AgentModel
- Manager
- AgentLoginInvocationFor
- switch_workstate.go
- MentionInput.tsx
- OverviewRuns.tsx
- .sendOnce
- toolPresentation.ts
- .stopIdle
- Bubble.tsx
- timeline.ts
- .AnswerInteractive
- .sessionContext
- agentProcess
- Composer.tsx
- elicitationQuestions
- SendRequest
- composerAttachmentDraftStore.ts
- auth_claude.go
- Job
- jobState
- Manager
- .append
- .applySessionControls
- OverviewPanel.tsx
- appTool.ts
- agent_options.go
- CodeCard.tsx
- sessionView.ts
- SideChatPanel.tsx
- activeTurn
- agentPolicy
- .configuredModeState
- connectionState
- Manager
- agentPolicyForAgent
- ModeState
- mentions.tsx
- .connectWithHandler
- decideBudgetAdmission
- capabilities.go
- useComposerDraft.ts
- TokenStats.tsx
- useHistoryWindow.ts
- models.go
- SpawnRequest
- requestedModelProvider
- .restoreTurnResult
- MessageAttachments.tsx
- outline.ts
- .resumeLockedOnce
- configureCodexEnv
- .answerSavedQuestion
- .modelSwitchContext
- composerTokens.ts
- OverviewActivity.tsx
- threadModelSelection.ts
- useThreadFind.ts
- sessionModelState
- .buildProcessEnv
- .Cancel
- cloudLaunchAuth
- .StartTurn
- normalized
- useComposerContexts.ts
- auth_kimi.go
- Manager
- .prepareModeForTurn
- FileReaderPanel.tsx
- SpreadsheetGrid.tsx
- CodeDiffPanel.tsx
- GoalStatusBar.tsx
- SidePanelTabs.tsx
- .WaitThreads
- overviewCopy.ts
- pickerMotion.tsx
- SidePanelState.tsx
- SwarmOverviewPanel.tsx
- newPermissionID
- .prepareFolders
- applyProjectFolders
- composerAttachmentTypes.ts
- DiffView.tsx
- Reply.tsx
- Reactions.tsx
- ToolActivityReveal.tsx
- .CreateThread
- AgentTabs.tsx
- MarkdownArtifact.worker.mjs
- ThreadView.tsx
- .readTextFile
- .runNativeSteerCall
- .Start
- Store
- CloudGitSection.tsx
- composerDraftChanges.ts
- FileActions.tsx
- ModelSelect.tsx
- QuestionPermissionCard.tsx
- SessionLivenessIndicator.tsx
- useCloudThreadRepoActions.ts
- .ClearGoal
- .checkPrivacy
- .resolveAgentModelAlias
- .widgetPublish
- memoryPressure
- MarkdownArtifact.tsx
- SidePanelDrawer.tsx
- TerminalPanel.tsx
- ThreadModelPicker.tsx
- .SetDeferredMCPTools
- isolateProcess
- isolateProcess
- AcpStateBadge.tsx
- DictationControls.tsx
- MermaidDiagram.tsx
- SelectionContextToolbar.tsx
- SessionTitlebar.tsx
- useLiveSessionSend.ts
- useThreadJump.ts
- ViewPanel.tsx
- VoiceVisualizer.tsx
- WordFileView.tsx
- PendingSessionHistory.worker.mjs

## God Nodes (most connected - your core abstractions)
1. `AgentConfig` - 108 edges
2. `CanonicalAgentName()` - 75 edges
3. `Manager` - 58 edges
4. `Job` - 53 edges
5. `jobState` - 38 edges
6. `Config` - 36 edges
7. `eventView` - 35 edges
8. `SpawnRequest` - 31 edges
9. `agentPolicyForAgent()` - 27 edges
10. `firstNonEmpty()` - 27 edges

## Surprising Connections (you probably didn't know these)
- `advertisedModelsKeyFor()` --calls--> `CanonicalAgentName()`  [INFERRED]
  src/acp/advertised_models.go → src/acp/config.go
- `advertisedModelsKeyFor()` --calls--> `agentOwnsModelMetadata()`  [INFERRED]
  src/acp/advertised_models.go → src/acp/model_capabilities.go
- `agentNotice()` --calls--> `CanonicalAgentName()`  [INFERRED]
  src/acp/agent_notice.go → src/acp/config.go
- `ResolveAgentSelector()` --calls--> `CanonicalAgentName()`  [INFERRED]
  src/acp/agent_selector.go → src/acp/config.go
- `antigravityFailure()` --calls--> `CanonicalAgentName()`  [INFERRED]
  src/acp/antigravity_failure.go → src/acp/config.go

## Import Cycles
- None detected.

## Communities (182 total, 27 thin omitted)

### Community 0 - "eventView"
Cohesion: 0.07
Nodes (41): attachmentResourceResolver, stoppedTurnState(), acpEventEnvelope(), acpModeEvent(), acpToolEvents(), childSessionIDs(), EventFromJob(), eventFromView() (+33 more)

### Community 1 - "usage.go"
Cohesion: 0.08
Nodes (41): activeGoalTurnStartedAt(), jobState, Time, Mutex, Usage, addUsageDelta(), dropTotalOnly(), firstIntField() (+33 more)

### Community 2 - ".applyJobUpdate"
Cohesion: 0.06
Nodes (34): agentNotice(), DecodedSessionUpdate, antigravityFailure(), jobState, DecodedSessionUpdate, codexHiddenWarning(), DecodedSessionUpdate, nativeSteerResponse (+26 more)

### Community 3 - "AgentConfig"
Cohesion: 0.07
Nodes (30): AdapterLaunch, AdapterResolver, AgentCatalog, AgentConfig, AgentConfigSource, codexCachedModels(), codexModelMetadata, Config (+22 more)

### Community 4 - "firstNonEmpty"
Cohesion: 0.07
Nodes (35): addOpenCodeReasoningVariant(), appendOpenCodeInstructions(), Manager, ModelProvider, ModelProviderConfig, shouldWriteOpenCodeProviderConfig(), openCodeConfigContent, openCodeModelConfig (+27 more)

### Community 5 - "PreviewPanel.tsx"
Cohesion: 0.09
Nodes (36): BROWSER_ANNOTATION_CAPTURE_SCRIPT, BrowserAnnotationCapture, captureBrowserAnnotation(), clearBrowserAnnotationCapture(), isBrowserAnnotationCancelled(), FindBar(), FindControls, DocumentView (+28 more)

### Community 6 - "runAntigravityWizard"
Cohesion: 0.08
Nodes (39): agentMetadataSource, AgentModelCatalog, antigravityCatalog(), antigravityModels(), antigravityProbeKey(), cloneAgentModelCatalog(), cutAntigravityThoughtLevel(), finishAntigravityProbe() (+31 more)

### Community 7 - "toolcontent.go"
Cohesion: 0.10
Nodes (38): Manager, ACPToolCall, ToolCallUpdate, boundedRawInput(), boundedRawOutput(), clampToolText(), decodeContentBlock(), decodeToolContent() (+30 more)

### Community 8 - "MessageMarkdown.tsx"
Cohesion: 0.07
Nodes (32): CodeBlock(), ConnectCard(), AnchorComponent, BaseMarkdown(), CHAT_REMARK_PLUGINS, connectCardPlugins(), escapeRegExp(), fileReferenceTextNodes() (+24 more)

### Community 9 - "auth_profile.go"
Cohesion: 0.14
Nodes (37): AgentAPIKeySpec, AgentAuthConfig, resolveAntigravityAuth(), resolveCopilotAuth(), resolveKimiAuth(), resolveMicrosoftCopilotAuth(), AgentAPIKey(), antigravityAuthStatus() (+29 more)

### Community 10 - "ActivityBlock.tsx"
Cohesion: 0.08
Nodes (28): ACPEventHeader(), ActivityBlock, ActivityToolDisclosure, ToolEntry, EditDiffBlock, EditDiffFile, hasInlineDiff(), isRenderableDiff() (+20 more)

### Community 11 - "acpTranscriptBuffer"
Cohesion: 0.10
Nodes (19): acpTranscriptBuffer, acpTranscriptBuffers, acpTranscriptRun, jobState, AssistantPhase, Builder, readAssistantChunk(), assistantChunk (+11 more)

### Community 12 - "mcp_servers.go"
Cohesion: 0.10
Nodes (31): antigravityFlagValue(), antigravityMCPConfig(), closeAntigravityProfile(), Manager, CancelFunc, Context, linkAntigravityProfile(), removeAntigravityProfile() (+23 more)

### Community 13 - "CanonicalAgentName"
Cohesion: 0.12
Nodes (32): ResolveAgentSelector(), AgentAuthStatus, disconnectMicrosoftCopilotAuth(), Context, microsoftCopilotLoginCommand(), disconnectMuseAuth(), Context, agentManualDisconnect() (+24 more)

### Community 14 - "MCPTools"
Cohesion: 0.11
Nodes (24): AgentOptionsRequest, Manager, Context, AskUserInput, AskUserOutput, Context, Server, NewMCPTools() (+16 more)

### Community 15 - ".toolCallSubagent"
Cohesion: 0.12
Nodes (22): decodeProviderSubagent(), decodeProviderSubagents(), jobState, Manager, DecodedSessionUpdate, jobState, PlanEntry, ProviderSubagentEvent (+14 more)

### Community 16 - "process.go"
Cohesion: 0.11
Nodes (24): agentAuthMethod, configureCopilotPrompt(), addCommandDirToPath(), addPathDirsToPath(), agentAPIKeySourceEnv(), appendMissing(), authMissingEnvName(), autoAuthMethod() (+16 more)

### Community 17 - "Transcript.tsx"
Cohesion: 0.09
Nodes (20): ArtifactBlock, AssistantMarkdown(), LiveEvent, MarkdownImage(), MarkdownImageLinkContext, PresentedContent(), SessionErrorAction, SessionErrorNotice() (+12 more)

### Community 18 - "Manager"
Cohesion: 0.12
Nodes (14): Manager, AgentTask, Error, jobState, RawMessage, agentWork, jobState, Manager (+6 more)

### Community 19 - ".delete"
Cohesion: 0.13
Nodes (13): answerPreparer, configureMusePrompt(), linkMuseConfig(), Manager, ACPPermission, Context, jobState, isPlanApprovalPermission() (+5 more)

### Community 20 - "AgentModel"
Cohesion: 0.17
Nodes (22): AgentModel, Manager, addModelAlias(), addModelAliases(), addReasoningEffort(), agentOwnsModelMetadata(), agentReasoningCapabilities(), containsString() (+14 more)

### Community 21 - "Manager"
Cohesion: 0.14
Nodes (18): createdSession, Manager, Context, jobState, Mutex, RWMutex, Service, Session (+10 more)

### Community 22 - "AgentLoginInvocationFor"
Cohesion: 0.10
Nodes (23): AgentLoginInvocation, antigravityExecutable(), Manager, Context, museAccountState(), museLoginInvocation(), prepareMuseEnv(), resolveMuseAuth() (+15 more)

### Community 23 - "switch_workstate.go"
Cohesion: 0.13
Nodes (25): DecisionLister, gitStateOutput, HandoverDecision, assembleWorkState(), decisionsState(), formatGitState(), gitWorkState(), Manager (+17 more)

### Community 24 - "MentionInput.tsx"
Cohesion: 0.16
Nodes (21): ComposerSuggestions(), SuggestionItem, SuggestionSection, fuzzyMatch, fuzzyRank(), greedyFrom(), decodeMentions(), encodeMention() (+13 more)

### Community 25 - "OverviewRuns.tsx"
Cohesion: 0.10
Nodes (19): compactModel(), firstText(), humanizeSubagentTask(), OverviewRuns(), RunStatus, SectionHeader(), SEGMENT_CLASS, STAGES (+11 more)

### Community 26 - ".sendOnce"
Cohesion: 0.13
Nodes (16): InternalTurnRequest, isMissingACPSession(), retryTurnSession, jobState, Message, MessageContext, SteerRequest, Time (+8 more)

### Community 27 - "toolPresentation.ts"
Cohesion: 0.17
Nodes (26): agentActions, agentToolLabel(), callLabel(), callMeta(), categoryPhrases, cleanTitle(), commandText(), fetchURL() (+18 more)

### Community 28 - ".stopIdle"
Cohesion: 0.12
Nodes (11): Manager, Context, jobState, jobState, Manager, Context, Duration, jobState (+3 more)

### Community 29 - "Bubble.tsx"
Cohesion: 0.12
Nodes (15): Bubble, isVisibleToolBlock(), ToolBlock, ContextChip(), DeliveryStatus(), MessageDeliveryActions, MessageContexts(), ThinkingBlock() (+7 more)

### Community 30 - "timeline.ts"
Cohesion: 0.16
Nodes (25): ActivityEventItem, buildTimeline(), classifyTurnItems(), eventActivityEntries(), EventTimelineItem, groupActivities(), hasVisibleACPSurface(), hasWorkingStatusSurface() (+17 more)

### Community 31 - ".AnswerInteractive"
Cohesion: 0.14
Nodes (15): jobState, Manager, ACPPermission, ACPToolCall, Context, Error, jobState, RawMessage (+7 more)

### Community 32 - ".sessionContext"
Cohesion: 0.14
Nodes (16): effectiveMCPServerPolicy(), Manager, Context, Session, mcpServerPolicyForSourceType(), restrictedWorkerPolicy(), freezeTurnPrompt(), Manager (+8 more)

### Community 33 - "agentProcess"
Cohesion: 0.17
Nodes (9): agentProcess, cloudOAuthLease, Manager, CancelFunc, Context, jobState, Peer, Time (+1 more)

### Community 34 - "Composer.tsx"
Cohesion: 0.14
Nodes (13): ComposerCard(), ComposerAttachmentInput(), ComposerAttachmentList(), ComposerAttachmentMenuRow(), ComposerFrame(), GoalChip(), GoalUnsupportedRow(), MentionTextarea() (+5 more)

### Community 35 - "elicitationQuestions"
Cohesion: 0.16
Nodes (20): companionOtherBase(), elicitationContentValue(), elicitationOptionDescription(), elicitationOptions(), elicitationQuestions(), encodeElicitationResponse(), enumOptions(), Manager (+12 more)

### Community 36 - "SendRequest"
Cohesion: 0.17
Nodes (14): Manager, Context, Session, SteerRequest, inputReceipts(), inputBehavior, Attachment, MessageContext (+6 more)

### Community 37 - "composerAttachmentDraftStore.ts"
Cohesion: 0.21
Nodes (21): attachmentFromUnknown(), attachmentsFromRecord(), clearLegacyUploadedAttachments(), deleteAttachmentDraft(), DraftRecord, draftRecordKey(), legacyAttachmentKey(), loadAttachmentDraft() (+13 more)

### Community 38 - "auth_claude.go"
Cohesion: 0.14
Nodes (18): claudeAccessToken(), claudeAuthFailure(), claudeKeychainItemExists(), claudeKeychainService(), claudeProfileAuthAvailable(), claudeSDKConfigDir(), claudeStoredAccessToken(), jobState (+10 more)

### Community 39 - "Job"
Cohesion: 0.20
Nodes (15): CompletionPrompt(), HydrationView, Job, cloneMap(), clonePermissions(), clonePlanEntries(), CloneToolCalls(), cloneToolRuntime() (+7 more)

### Community 40 - "jobState"
Cohesion: 0.10
Nodes (8): jobState, activeTurn, AgentTask, Builder, Modules, Mutex, RWMutex, AgentSession

### Community 41 - "Manager"
Cohesion: 0.20
Nodes (8): sessionModelProvider(), Manager, AgentSelection, Context, jobState, Session, shortLaunchError(), switchOptions

### Community 42 - ".append"
Cohesion: 0.12
Nodes (9): Manager, jobState, endedTask, Manager, Context, Manager, Context, Session (+1 more)

### Community 43 - ".applySessionControls"
Cohesion: 0.19
Nodes (13): AgentSupportsCompact(), jobState, Manager, Context, Event, jobState, RawMessage, offers() (+5 more)

### Community 44 - "OverviewPanel.tsx"
Cohesion: 0.16
Nodes (16): countOf(), ActionRow(), branchHasCommits(), canCompactSession(), canMergeIntoMain(), canReviewSession(), codeReviewPrompt(), GitSection() (+8 more)

### Community 45 - "appTool.ts"
Cohesion: 0.19
Nodes (16): AppDeliverableCard, kindIcon(), PendingApp(), SavedApp(), APP_TOOLS, AppToolResult, asRecord(), extractCandidate() (+8 more)

### Community 46 - "agent_options.go"
Cohesion: 0.24
Nodes (12): codexModelProviderIDs(), filterAgentNames(), filterModels(), Manager, ModelProvider, modelMatches(), modelOptionForCatalogModel(), modelOptionsForCatalogModels() (+4 more)

### Community 47 - "CodeCard.tsx"
Cohesion: 0.19
Nodes (15): CodeCard(), codeChild(), displayLanguage(), fencedCode(), freshTokens(), LANGUAGE_LABELS, languageFromClass(), nodeText() (+7 more)

### Community 48 - "sessionView.ts"
Cohesion: 0.21
Nodes (15): acpSnapshotEvents(), deriveSessionView(), goalIsActive(), hasStoredAssistantMessage(), isACPStateRunning(), latestACPGoalRequested(), latestACPModeState(), latestGoalEvent() (+7 more)

### Community 49 - "SideChatPanel.tsx"
Cohesion: 0.26
Nodes (16): LiveSideChatTurn, newSideChatID(), PendingSideChatTurn, SideChatPanel(), compareEvents(), eventTime(), latestSideChatID(), latestSideChatText() (+8 more)

### Community 50 - "activeTurn"
Cohesion: 0.15
Nodes (6): CompletionMode, grokInterjection, activeTurn, CancelFunc, Context, Duration

### Community 51 - "agentPolicy"
Cohesion: 0.16
Nodes (9): AgentOptions, agentPolicy, AgentOptionsForConfig(), configuredSessionModel(), nestedMap(), reasoningEffortValues(), watchedSourceType(), ReasoningEffortOption (+1 more)

### Community 52 - ".configuredModeState"
Cohesion: 0.23
Nodes (10): Manager, Context, configOptionValuesForError(), cutReasoningEffort(), Manager, Context, Peer, SessionID (+2 more)

### Community 53 - "connectionState"
Cohesion: 0.18
Nodes (12): Handler, jobState, Mutex, RawMessage, SessionID, newConnectionState(), sessionMetadataUpdate(), connectionState (+4 more)

### Community 54 - "Manager"
Cohesion: 0.17
Nodes (7): Session, jobFromSession(), newIdleJob(), Manager, jobState, Session, inactiveJobState()

### Community 55 - "agentPolicyForAgent"
Cohesion: 0.18
Nodes (7): advertisedModelsKeyFor(), Manager, advertisedModelsKey, systemPromptMeta(), Context, agentPolicyForAgent(), KeepsStartPrompt()

### Community 56 - "ModeState"
Cohesion: 0.19
Nodes (13): Peer, baselineModeID(), firstModeSnapshot(), firstSessionMode(), SessionMode, preferredBaselineModeID(), SessionMode, modeRequestError() (+5 more)

### Community 57 - "mentions.tsx"
Cohesion: 0.16
Nodes (8): Mention, MentionPill(), MentionText(), PopoverPos, pluginIdFromTarget(), QueuedPromptList(), queueOrderSignature(), queueSignature()

### Community 58 - ".connectWithHandler"
Cohesion: 0.17
Nodes (10): agentConn, CancelFunc, Handler, MessageConn, ModelProviderConfig, RawMessage, supportedMCPRefresh(), MCPCatalog (+2 more)

### Community 59 - "decideBudgetAdmission"
Cohesion: 0.24
Nodes (12): budgetProvider(), decideBudgetAdmission(), Manager, Context, Duration, QueuedMessage, Session, Time (+4 more)

### Community 60 - "capabilities.go"
Cohesion: 0.26
Nodes (13): boolMeta(), Manager, InitializeResponse, RawMessage, Session, hasTurnContextCapability(), implicitAntigravityQueueing(), initializeMetaFlag() (+5 more)

### Community 61 - "useComposerDraft.ts"
Cohesion: 0.25
Nodes (14): InlineToken, pruneTokens(), ComposerDraft, draftStore(), emptyDraft(), inlineTokenFrom(), normalizedDraft(), readStoredDraft() (+6 more)

### Community 62 - "TokenStats.tsx"
Cohesion: 0.22
Nodes (12): leftTone(), LEVEL_TEXT, LEVELS, limitLabel(), LimitRow(), limitWarning(), lowestLeft(), ProviderQuota (+4 more)

### Community 63 - "useHistoryWindow.ts"
Cohesion: 0.24
Nodes (12): AnchorViewport, captureReadingAnchor(), computeAnchorDrift(), measureAnchor(), ReadingAnchor, restoreReadingAnchor(), shouldTriggerHistoryLoad(), useHistoryWindow() (+4 more)

### Community 64 - "models.go"
Cohesion: 0.31
Nodes (13): acpSessionInfo, configOptionMeta, configOptionValueAvailable(), configuredAgentReasoningEffort(), RawMessage, newACPSessionInfo(), NormalizeAgentReasoningEffort(), parseConfigOptionValues() (+5 more)

### Community 65 - "SpawnRequest"
Cohesion: 0.23
Nodes (6): Modules, Manager, SpawnRequest, Manager, Context, CreateSession

### Community 66 - "requestedModelProvider"
Cohesion: 0.27
Nodes (6): Manager, AgentSelection, Context, Session, sameSelection(), requestedModelProvider()

### Community 67 - ".restoreTurnResult"
Cohesion: 0.22
Nodes (7): Duration, Manager, ACPPermission, Context, jobState, sortedPermissions(), WaitRequest

### Community 68 - "MessageAttachments.tsx"
Cohesion: 0.27
Nodes (13): attachmentContentUrl(), attachmentKey(), attachmentStatus(), AttachmentStatusBadge(), AttachmentTile(), attachmentTitle(), FileAttachmentPill(), formatAttachmentSize() (+5 more)

### Community 69 - "outline.ts"
Cohesion: 0.25
Nodes (11): Answer, answerSources(), buildOutline(), inlineText(), itemTime(), OutlineEntry, outlineParagraphs(), Anchor (+3 more)

### Community 70 - ".resumeLockedOnce"
Cohesion: 0.36
Nodes (6): sessionMaterializesOnPrompt(), Manager, Context, jobState, Modules, Session

### Community 71 - "configureCodexEnv"
Cohesion: 0.28
Nodes (12): codexLaunchProvider(), codexNativeOpenAIProvider(), codexOnLocalModel(), codexProvider(), codexProviderKeyID(), configureCodexEnv(), decodeCodexConfig(), ModelProvider (+4 more)

### Community 72 - ".answerSavedQuestion"
Cohesion: 0.21
Nodes (8): trimmedAnswers(), InteractiveAnswer, InteractiveAnswerValue, Manager, ACPPermission, ACPQuestion, Context, questionAnswers()

### Community 73 - ".modelSwitchContext"
Cohesion: 0.27
Nodes (10): eventContextEntries(), Manager, ACPToolCall, Event, Message, Time, preservesContext(), recordText() (+2 more)

### Community 74 - "composerTokens.ts"
Cohesion: 0.24
Nodes (11): ActiveTrigger, backwardDeleteRange(), expandTokens(), findActiveTrigger(), isTokenAt(), prevGraphemeStart(), prevWordStart(), Segment (+3 more)

### Community 75 - "OverviewActivity.tsx"
Cohesion: 0.24
Nodes (10): ContextFilesSection(), HandoffPreview(), insideRoots(), OverviewActivity(), Plan, PlanRow(), PlansSection(), ToolsSection() (+2 more)

### Community 76 - "threadModelSelection.ts"
Cohesion: 0.19
Nodes (9): isLocalModelProvider(), LOCAL_MODEL_PROVIDERS, modelChangeResult, ModelPreflight, normalizeModelProvider(), pendingThreadModelApplied(), preflightState, ThreadModelBaseline (+1 more)

### Community 77 - "useThreadFind.ts"
Cohesion: 0.26
Nodes (11): clearHighlights(), ensureHighlightStyle(), HighlightConstructor, HighlightRegistry, highlightSupport(), matchRanges(), paintHighlights(), scrollRangeIntoView() (+3 more)

### Community 78 - "sessionModelState"
Cohesion: 0.29
Nodes (5): advertisedModelList, contextTagBase(), sortedKeys(), unadvertisedModelError(), sessionModelState

### Community 79 - ".buildProcessEnv"
Cohesion: 0.21
Nodes (6): prepareCopilotEnv(), firstError(), Manager, normalizeEnv(), ModelProviderConfig, modelProviderSecretEnvNames()

### Community 80 - ".Cancel"
Cohesion: 0.31
Nodes (4): Manager, Context, jobState, cancelTarget

### Community 81 - "cloudLaunchAuth"
Cohesion: 0.31
Nodes (5): cloudKeyEnv(), Manager, Context, cloudLaunchAuth, Profile

### Community 82 - ".StartTurn"
Cohesion: 0.36
Nodes (7): Manager, Context, mapTurnError(), sendRequestFromTurn(), CancelRequest, TurnRequest, TurnResult

### Community 83 - "normalized"
Cohesion: 0.31
Nodes (7): MessageMarkdown, PermissionCard(), normalized(), formatCardExpiry(), normalizeRequestKind(), VaultApprovalCard(), VaultRequestCard()

### Community 84 - "useComposerContexts.ts"
Cohesion: 0.42
Nodes (10): contextKey(), contextStore(), legacyQuoteKey(), persistedContext(), readContexts(), readLegacyQuotes(), storedContext(), supportedContexts() (+2 more)

### Community 85 - "auth_kimi.go"
Cohesion: 0.31
Nodes (8): Manager, kimiAuthPath(), kimiModelConfigReady(), kimiTokenAvailable(), readKimiConfig(), kimiConfig, kimiModelAlias, kimiProvider

### Community 86 - "Manager"
Cohesion: 0.36
Nodes (4): CompactRequest, Manager, Context, PromptRequest

### Community 87 - ".prepareModeForTurn"
Cohesion: 0.51
Nodes (5): Manager, Context, jobState, Peer, SessionID

### Community 88 - "FileReaderPanel.tsx"
Cohesion: 0.20
Nodes (4): FileReaderPanel, PDFFileView, SpreadsheetFileView, WordFileView

### Community 89 - "SpreadsheetGrid.tsx"
Cohesion: 0.24
Nodes (7): SpreadsheetFileView(), Cell, fontFamily(), Pane(), PlacedImage, rectangle(), spreadsheetDigitWidth()

### Community 90 - "CodeDiffPanel.tsx"
Cohesion: 0.25
Nodes (5): CodeDiffPanel, shortRef(), UnifiedChangedFile, UnifiedDiffSource, useCodeDiffSource()

### Community 91 - "GoalStatusBar.tsx"
Cohesion: 0.28
Nodes (5): GoalStatusBar(), goalStatusLabel(), goalTokenProgress(), numberFormatter, NumberRoll

### Community 93 - ".WaitThreads"
Cohesion: 0.36
Nodes (4): Manager, Context, Duration, ThreadResults

### Community 94 - "overviewCopy.ts"
Cohesion: 0.29
Nodes (4): markdownFileName(), overviewText, saveMarkdown(), Use

### Community 95 - "pickerMotion.tsx"
Cohesion: 0.29
Nodes (5): EASE, Pop, Roll, SWAP, useWidthTransition()

### Community 96 - "SidePanelState.tsx"
Cohesion: 0.32
Nodes (6): clampWidth(), isFileReader(), PanelStates, SavedPanel, SidePanelCloseGuard, useSidePanelState()

### Community 98 - "newPermissionID"
Cohesion: 0.38
Nodes (5): newPermissionID(), Manager, Context, VaultApprovalSpec, VaultRequestSpec

### Community 99 - ".prepareFolders"
Cohesion: 0.43
Nodes (4): Folder, Manager, Context, RuntimeDirectory

### Community 100 - "applyProjectFolders"
Cohesion: 0.48
Nodes (5): applyProjectFolders(), Manager, Context, Service, PlaceInProject()

### Community 102 - "DiffView.tsx"
Cohesion: 0.33
Nodes (4): collapsedLineCount(), DiffHunkTable, DiffView, Hunk()

### Community 103 - "Reply.tsx"
Cohesion: 0.33
Nodes (4): MarkdownText, REMARK_PLUGINS, ReplyActions, ReplyBar()

### Community 104 - "Reactions.tsx"
Cohesion: 0.29
Nodes (3): MORE_REACTIONS, QUICK_REACTIONS, ReactionActions

### Community 105 - "ToolActivityReveal.tsx"
Cohesion: 0.43
Nodes (6): end, labelSweep(), playSweep(), rowSweep(), Sweep, ToolActivityReveal()

### Community 106 - ".CreateThread"
Cohesion: 0.33
Nodes (5): Manager, Context, QueuedMessage, ThreadCreation, ThreadCreationResult

### Community 107 - "AgentTabs.tsx"
Cohesion: 0.53
Nodes (4): AgentChoice, AgentTabs(), selectTab(), useAgentSwipe()

### Community 108 - "MarkdownArtifact.worker.mjs"
Cohesion: 0.33
Nodes (3): client, code, result

### Community 109 - "ThreadView.tsx"
Cohesion: 0.33
Nodes (3): EMPTY_OVERVIEW, ThreadChatView, ThreadDetailsView

### Community 110 - ".readTextFile"
Cohesion: 0.60
Nodes (3): Manager, Error, RawMessage

### Community 111 - ".runNativeSteerCall"
Cohesion: 0.40
Nodes (4): Manager, Context, jobState, PromptRequest

### Community 112 - ".Start"
Cohesion: 0.60
Nodes (3): Manager, Context, QueuedMessage

### Community 113 - "Store"
Cohesion: 0.40
Nodes (5): Store, MessageAppender, SessionEventStore, SessionGoalStore, SessionTranscriptReader

### Community 117 - "FileActions.tsx"
Cohesion: 0.60
Nodes (3): FileActions(), FileFolderFallback(), useOpenFileFolder()

### Community 119 - "QuestionPermissionCard.tsx"
Cohesion: 0.70
Nodes (4): answerText(), optionText(), QuestionAnswer, QuestionPermissionCard()

### Community 120 - "SessionLivenessIndicator.tsx"
Cohesion: 0.60
Nodes (4): detailFor(), livenessLabel(), SessionLivenessIndicator(), TurnActivity

### Community 121 - "useCloudThreadRepoActions.ts"
Cohesion: 0.50
Nodes (4): applyRepoAction(), RepoAction, RepoActionResult, useCloudThreadRepoActions()

### Community 123 - ".ClearGoal"
Cohesion: 0.50
Nodes (3): Manager, Context, jobState

### Community 126 - ".widgetPublish"
Cohesion: 0.50
Nodes (3): Manager, Error, RawMessage

## Knowledge Gaps
- **175 isolated node(s):** `Manager`, `jobState`, `Manager`, `Manager`, `jobState` (+170 more)
  These have ≤1 connection - possible missing edges or undocumented components.
- **27 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `AgentConfig` connect `AgentConfig` to `usage.go`, `firstNonEmpty`, `runAntigravityWizard`, `auth_profile.go`, `mcp_servers.go`, `CanonicalAgentName`, `process.go`, `AgentModel`, `Manager`, `AgentLoginInvocationFor`, `Manager`, `.applySessionControls`, `agent_options.go`, `agentPolicy`, `.configuredModeState`, `connectionState`, `agentPolicyForAgent`, `.connectWithHandler`, `capabilities.go`, `SpawnRequest`, `.resumeLockedOnce`, `configureCodexEnv`, `.buildProcessEnv`, `cloudLaunchAuth`, `auth_kimi.go`, `.prepareFolders`, `.checkPrivacy`, `.resolveAgentModelAlias`?**
  _High betweenness centrality (0.072) - this node is a cross-community bridge._
- **Why does `CanonicalAgentName()` connect `CanonicalAgentName` to `eventView`, `.applyJobUpdate`, `AgentConfig`, `firstNonEmpty`, `runAntigravityWizard`, `auth_profile.go`, `.toolCallSubagent`, `process.go`, `AgentModel`, `AgentLoginInvocationFor`, `.stopIdle`, `.sessionContext`, `auth_claude.go`, `Manager`, `.applySessionControls`, `agent_options.go`, `agentPolicy`, `Manager`, `agentPolicyForAgent`, `ModeState`, `.connectWithHandler`, `capabilities.go`, `models.go`, `SpawnRequest`, `requestedModelProvider`, `.resumeLockedOnce`, `configureCodexEnv`, `.buildProcessEnv`?**
  _High betweenness centrality (0.067) - this node is a cross-community bridge._
- **Why does `Job` connect `Job` to `eventView`, `SpawnRequest`, `.restoreTurnResult`, `SendRequest`, `jobState`, `MCPTools`, `.Cancel`, `.Start`, `activeTurn`, `Manager`, `Manager`, `Manager`, `ModeState`, `AgentLoginInvocationFor`, `.sendOnce`, `decideBudgetAdmission`, `.WaitThreads`?**
  _High betweenness centrality (0.039) - this node is a cross-community bridge._
- **Are the 69 inferred relationships involving `CanonicalAgentName()` (e.g. with `advertisedModelsKeyFor()` and `agentNotice()`) actually correct?**
  _`CanonicalAgentName()` has 69 INFERRED edges - model-reasoned connections that need verification._
- **What connects `Manager`, `jobState`, `Manager` to the rest of the system?**
  _175 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `eventView` be split into smaller, more focused modules?**
  _Cohesion score 0.07191780821917808 - nodes in this community are weakly interconnected._
- **Should `usage.go` be split into smaller, more focused modules?**
  _Cohesion score 0.0750925436277102 - nodes in this community are weakly interconnected._Interactive graph: regenerate with `graphify update` on a scratch copy (see matrix.md).
