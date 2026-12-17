package acp

import (
	"encoding/json"
	"strings"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/protocol"
)

const providerSubagentsMetaKey = "providerSubagents"

type providerSubagentHint struct {
	summary string
	status  sessionevents.ProviderSubagentStatus
}

type providerSubagentUpdate struct {
	subagents []sessionevents.ProviderSubagentEvent
	consume   bool
}

// providerSubagentFromUpdate publishes subagent panel records and decides which
// updates to keep out of the main transcript.
func providerSubagentFromUpdate(job *jobState, update acpschema.DecodedSessionUpdate) providerSubagentUpdate {
	agent := job.ACPAgent
	switch event := update.(type) {
	case acpschema.SessionInfoSessionUpdate:
		subagents := providerSubagentsFromMeta(agent, event.Meta, providerSubagentHint{})
		job.noteSubagentPrompts(subagents)
		return providerSubagentUpdate{subagents: subagents, consume: len(subagents) > 0}
	case acpschema.ToolCallSessionUpdate:
		return job.toolCallSubagent(event.ToolCallID, event.Meta, event.Title, rawInputMap(event.RawInput))
	case acpschema.ToolCallUpdateSessionUpdate:
		return job.toolCallSubagent(event.ToolCallID, event.Meta, "", rawInputMap(event.RawInput))
	case acpschema.AgentMessageChunkUpdate:
		return providerSubagentUpdate{subagents: providerSubagentsFromMeta(agent, event.Meta, providerSubagentHint{summary: "Subagent message", status: sessionevents.SubagentRunning})}
	case acpschema.AgentThoughtChunkUpdate:
		return providerSubagentUpdate{subagents: providerSubagentsFromMeta(agent, event.Meta, providerSubagentHint{summary: "Subagent thinking", status: sessionevents.SubagentRunning})}
	default:
		return providerSubagentUpdate{}
	}
}

// toolCallSubagent publishes a tool call's subagent record and keeps a Claude
// subagent's own tool calls out of the main transcript. Claude marks only a
// call's first report with claudeCode.parentToolUseId, so the job remembers the id.
func (j *jobState) toolCallSubagent(id acpschema.ToolCallID, meta map[string]any, title string, rawInput map[string]any) providerSubagentUpdate {
	j.mu.Lock()
	defer j.mu.Unlock()
	claudeCode, _ := mapValue(meta["claudeCode"])
	toolName := strings.TrimSpace(stringValue(claudeCode["toolName"]))
	// Only the first report names the tool; later updates carry the rawInput.
	if toolName == "Agent" || toolName == "Task" {
		j.subagentSteps.markAgentCall(string(id))
	}
	j.subagentSteps.noteAgentPrompt(string(id), strings.TrimSpace(stringValue(rawInput["prompt"])))
	parent := strings.TrimSpace(stringValue(claudeCode["parentToolUseId"]))
	newNested := false
	if parent != "" {
		if j.subagentToolIDs == nil {
			j.subagentToolIDs = make(map[string]struct{})
		}
		_, seen := j.subagentToolIDs[string(id)]
		newNested = !seen
		j.subagentToolIDs[string(id)] = struct{}{}
	}
	_, nested := j.subagentToolIDs[string(id)]
	subagents := providerSubagentsFromMeta(j.ACPAgent, meta, providerSubagentHint{status: sessionevents.SubagentRunning})
	j.noteSubagentPromptsLocked(subagents)
	if newNested {
		if step := strings.TrimSpace(title); step != "" || toolName != "" {
			if step == "" {
				step = toolName
			}
			if event, ok := j.subagentSteps.addStep(j.ACPAgent, parent, step); ok {
				subagents = append(subagents, event)
			}
		}
	}
	if nested {
		if event, ok := j.subagentSteps.notePlan(j.ACPAgent, string(id), parent, toolName, rawInput); ok {
			subagents = append(subagents, event)
		}
	}
	return providerSubagentUpdate{subagents: subagents, consume: nested}
}

// notePlan turns a subagent's own TodoWrite or *__plan call into its Plan.
// Only a call's first report names its tool and parent, so both are kept by id;
// later reports carry the updated input and replace the plan.
func (t *subagentStepTracker) notePlan(agent, toolID, parent, toolName string, rawInput map[string]any) (sessionevents.ProviderSubagentEvent, bool) {
	if t.nestedParent == nil {
		t.nestedParent = make(map[string]string)
		t.nestedTool = make(map[string]string)
	}
	if parent != "" {
		t.nestedParent[toolID] = parent
	}
	if toolName != "" {
		t.nestedTool[toolID] = toolName
	}
	name := t.nestedTool[toolID]
	if name != "TodoWrite" && !strings.HasSuffix(name, "__plan") {
		return sessionevents.ProviderSubagentEvent{}, false
	}
	subagentID, ok := t.agentSubagent[t.nestedParent[toolID]]
	if !ok {
		return sessionevents.ProviderSubagentEvent{}, false
	}
	plan := planFromToolInput(rawInput)
	if len(plan) == 0 {
		return sessionevents.ProviderSubagentEvent{}, false
	}
	return sessionevents.ProviderSubagentEvent{Provider: CanonicalAgentName(agent), ID: subagentID, Plan: plan}, true
}

// planFromToolInput reads TodoWrite's todos[{content,status}] or a plan tool's
// steps[{text,status}].
func planFromToolInput(rawInput map[string]any) []sessionevents.PlanEntry {
	var out []sessionevents.PlanEntry
	read := func(key, textKey string) {
		items, _ := rawInput[key].([]any)
		for _, item := range items {
			m, _ := mapValue(item)
			text := strings.TrimSpace(stringValue(m[textKey]))
			if text == "" {
				continue
			}
			out = append(out, sessionevents.PlanEntry{Content: text, Status: strings.TrimSpace(stringValue(m["status"]))})
		}
	}
	read("todos", "content")
	read("steps", "text")
	return out
}

func (j *jobState) noteSubagentPrompts(subagents []sessionevents.ProviderSubagentEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.noteSubagentPromptsLocked(subagents)
}

func (j *jobState) noteSubagentPromptsLocked(subagents []sessionevents.ProviderSubagentEvent) {
	if CanonicalAgentName(j.ACPAgent) != AgentClaude {
		return
	}
	for _, subagent := range subagents {
		j.subagentSteps.noteSubagent(subagent.ID, strings.TrimSpace(subagent.Prompt))
	}
}

// subagentStepTracker maps a Claude Agent tool call to the subagent it started
// (by matching prompts) and counts that subagent's own tool calls.
type subagentStepTracker struct {
	agentCalls    map[string]struct{}
	agentPrompt   map[string]string // Agent toolCallId -> prompt
	promptSubID   map[string]string // prompt -> subagent id
	agentSubagent map[string]string // Agent toolCallId -> subagent id
	steps         map[string]int
	recent        map[string][]string
	nestedParent  map[string]string // subagent's own tool call id -> parent Agent call id
	nestedTool    map[string]string // subagent's own tool call id -> tool name
}

func (t *subagentStepTracker) markAgentCall(toolCallID string) {
	if t.agentCalls == nil {
		t.agentCalls = make(map[string]struct{})
	}
	t.agentCalls[toolCallID] = struct{}{}
}

func (t *subagentStepTracker) noteAgentPrompt(toolCallID, prompt string) {
	if _, ok := t.agentCalls[toolCallID]; !ok || prompt == "" {
		return
	}
	if t.agentPrompt == nil {
		t.agentPrompt = make(map[string]string)
	}
	t.agentPrompt[toolCallID] = prompt
	t.resolve()
}

func (t *subagentStepTracker) noteSubagent(subagentID, prompt string) {
	if prompt == "" {
		return
	}
	if t.promptSubID == nil {
		t.promptSubID = make(map[string]string)
	}
	t.promptSubID[prompt] = subagentID
	t.resolve()
}

// resolve links Agent calls and subagent records whichever arrived first.
func (t *subagentStepTracker) resolve() {
	for toolCallID, prompt := range t.agentPrompt {
		if subagentID, ok := t.promptSubID[prompt]; ok {
			if t.agentSubagent == nil {
				t.agentSubagent = make(map[string]string)
			}
			t.agentSubagent[toolCallID] = subagentID
		}
	}
}

func (t *subagentStepTracker) addStep(agent, parentToolID, step string) (sessionevents.ProviderSubagentEvent, bool) {
	subagentID, ok := t.agentSubagent[parentToolID]
	if !ok {
		return sessionevents.ProviderSubagentEvent{}, false
	}
	if t.steps == nil {
		t.steps = make(map[string]int)
		t.recent = make(map[string][]string)
	}
	t.steps[subagentID]++
	recent := append(t.recent[subagentID], step)
	if len(recent) > protocol.MaxSubagentSteps {
		recent = recent[len(recent)-protocol.MaxSubagentSteps:]
	}
	t.recent[subagentID] = recent
	return sessionevents.ProviderSubagentEvent{
		Provider:    CanonicalAgentName(agent),
		ID:          subagentID,
		Steps:       t.steps[subagentID],
		RecentSteps: append([]string(nil), recent...),
	}, true
}

// interruptProviderSubagents closes the subagents the session's agent process
// left open, since no process remains to report their end.
func (m *Manager) interruptProviderSubagents(job *jobState) {
	open, err := m.openProviderSubagents(job.ID)
	if err != nil {
		m.log.Error("load provider subagents", "session", job.ID, "error", err)
		return
	}
	interrupted := make([]sessionevents.ProviderSubagentEvent, 0, len(open))
	for _, subagent := range open {
		interrupted = append(interrupted, sessionevents.ProviderSubagentEvent{Provider: subagent.Provider, ID: subagent.ID, Status: sessionevents.SubagentCancelled})
	}
	m.publishProviderSubagents(job.eventView(), interrupted)
}

// openProviderSubagents lists the session's own subagents that have not
// reported an end.
func (m *Manager) openProviderSubagents(id string) ([]sessionevents.ProviderSubagentEvent, error) {
	events, err := m.store.LoadSessionOverviewEvents(id)
	if err != nil {
		return nil, err
	}
	var open []sessionevents.ProviderSubagentEvent
	for _, event := range events {
		subagent := event.ProviderSubagent
		if subagent != nil && event.ProjectionKey == sessionevents.ProviderSubagentProjectionKey(id, *subagent) && !subagent.Status.Ended() {
			open = append(open, *subagent)
		}
	}
	return open, nil
}

func providerSubagentsFromMeta(agent string, meta map[string]any, hint providerSubagentHint) []sessionevents.ProviderSubagentEvent {
	if meta == nil {
		return nil
	}
	switch CanonicalAgentName(agent) {
	case AgentCodex:
		provider, ok := mapValue(meta[codexMetaKey])
		if !ok {
			return nil
		}
		raw, ok := provider[providerSubagentsMetaKey]
		if !ok {
			return nil
		}
		return decodeProviderSubagents(raw, agent, hint)
	case AgentClaude:
		provider, ok := mapValue(meta["jaz"])
		if !ok {
			return nil
		}
		raw, ok := provider["providerSubagent"]
		if !ok {
			return nil
		}
		subagent := decodeProviderSubagent(raw, agent, hint)
		if subagent != nil {
			return []sessionevents.ProviderSubagentEvent{*subagent}
		}
	}
	return nil
}

func decodeProviderSubagents(raw any, agent string, hint providerSubagentHint) []sessionevents.ProviderSubagentEvent {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var subagents []sessionevents.ProviderSubagentEvent
	if err := json.Unmarshal(data, &subagents); err != nil {
		return nil
	}
	for i := range subagents {
		if !normalizeProviderSubagent(&subagents[i], agent, hint) {
			return nil
		}
	}
	return subagents
}

func decodeProviderSubagent(raw any, agent string, hint providerSubagentHint) *sessionevents.ProviderSubagentEvent {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var subagent sessionevents.ProviderSubagentEvent
	if err := json.Unmarshal(data, &subagent); err != nil {
		return nil
	}
	if !normalizeProviderSubagent(&subagent, agent, hint) {
		return nil
	}
	return &subagent
}

func normalizeProviderSubagent(subagent *sessionevents.ProviderSubagentEvent, agent string, hint providerSubagentHint) bool {
	subagent.ID = strings.TrimSpace(subagent.ID)
	subagent.ThreadID = strings.TrimSpace(subagent.ThreadID)
	if subagent.ID == "" {
		subagent.ID = subagent.ThreadID
	}
	if subagent.ID == "" {
		return false
	}
	if subagent.Provider == "" {
		subagent.Provider = CanonicalAgentName(agent)
	}
	if subagent.Status == "" {
		subagent.Status = hint.status
	}
	if subagent.Summary == "" {
		subagent.Summary = hint.summary
	}
	return true
}

func rawInputMap(raw json.RawMessage) map[string]any {
	var input map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &input)
	}
	return input
}

func mapValue(value any) (map[string]any, bool) {
	out, ok := value.(map[string]any)
	return out, ok
}
