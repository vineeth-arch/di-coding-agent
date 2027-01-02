package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/acp-transport/jsonrpc"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// ErrMessageNotFound means the thread has no message with that client request
// id; the rewind route answers 404.
var ErrMessageNotFound = errors.New("message not found in thread")

// ErrForkUnsupported means the thread's agent cannot fork a conversation at a
// message; the rewind route answers 501.
var ErrForkUnsupported = errors.New("conversation rewind is not supported by this agent")

// ForkThread starts a new thread holding the conversation of threadID up to
// just before the user message whose client request id is messageID, and
// returns its id. The adapter's history is forked at the assistant message
// that precedes it (session/fork with ForkMeta). Jaz keeps its own transcript
// too (user messages in the message table, assistant output as acp_message
// events whose text_run_id is "message:<adapter message id>"), so both are
// copied up to that point. The first message of a thread has no assistant
// message before it: the new thread is simply empty and starts a fresh agent
// session on its first prompt.
func (m *Manager) ForkThread(ctx context.Context, threadID, messageID string) (string, error) {
	session, err := m.store.LoadSession(threadID)
	if err != nil {
		return "", err
	}
	ref := session.RuntimeRef
	if ref == nil || CanonicalAgentName(ref.Agent) != AgentClaude {
		return "", ErrForkUnsupported
	}
	reader, okReader := m.store.(storage.MessageRecordReader)
	appender, okAppender := m.store.(storage.MessageRecordAppender)
	if !okReader || !okAppender {
		return "", errors.New("transcript storage cannot copy messages")
	}
	messages, err := reader.LoadMessageRecords(threadID)
	if err != nil {
		return "", err
	}
	events, err := m.store.LoadSessionEvents(threadID)
	if err != nil {
		return "", err
	}
	point, err := findForkPoint(messages, events, messageID)
	if err != nil {
		return "", err
	}

	newRef := *ref
	newRef.SessionID = ""
	newRef.AdditionalDirectories = slices.Clone(ref.AdditionalDirectories)
	if point.assistantID != "" {
		if ref.SessionID == "" {
			return "", errors.New("thread has no agent session to fork")
		}
		if newRef.SessionID, err = m.forkAgentSession(ctx, session, point.assistantID); err != nil {
			return "", err
		}
	}
	forked, err := m.store.CreateSession(storage.CreateSession{
		Title: session.Title, TitleLocked: session.TitleLocked, Runtime: storage.RuntimeACP, RuntimeRef: &newRef,
		ModelProvider: session.ModelProvider, Model: session.Model, ReasoningEffort: session.ReasoningEffort,
		WorkspaceID: session.WorkspaceID, SpaceID: session.SpaceID, Supervised: session.Supervised,
	})
	if err != nil {
		return "", err
	}
	if session.ManualTitle {
		forked.ManualTitle = true
		if err := m.store.SaveSession(forked); err != nil {
			return "", m.abandonSession(forked, err)
		}
	}
	if err := appender.AppendMessageRecords(forked.ID, point.messages...); err != nil {
		return "", m.abandonSession(forked, err)
	}
	for i := range point.events {
		point.events[i].Seq, point.events[i].SessionID = 0, forked.ID
		if point.events[i].ACP != nil {
			acp := *point.events[i].ACP
			acp.ID, acp.SessionID = forked.ID, newRef.SessionID
			point.events[i].ACP = &acp
		}
	}
	if err := m.store.AppendSessionEvents(forked.ID, point.events...); err != nil {
		return "", m.abandonSession(forked, err)
	}
	m.publishSessionChanged(forked.ID)
	return forked.ID, nil
}

type forkPoint struct {
	assistantID string // adapter message id to fork after; empty for the first message
	messages    []storage.Message
	events      []sessionevents.Event
}

// msPrecision covers the storage clock: message times are kept to the
// millisecond, a turn's start is not.
const msPrecision = 2 * time.Millisecond

// findForkPoint cuts the transcript where the turn holding the user message
// with messageID began. A turn is bounded by its turn_finished event
// (turn_started_at names it), which orders the two tables without comparing a
// message's clock to an event's: a prompt that was steered into a running turn
// rewinds to that turn's start, and nothing of the previous turn's reply is
// dropped. Without any finished turn on record, the message's own time cuts.
func findForkPoint(messages []storage.Message, events []sessionevents.Event, messageID string) (forkPoint, error) {
	at := -1
	for i, message := range messages {
		for _, block := range message.Blocks {
			if block.Type == storage.BlockTypeClientRequest && block.RequestID == messageID {
				at = i
			}
		}
	}
	if at < 0 {
		return forkPoint{}, fmt.Errorf("%w: %q", ErrMessageNotFound, messageID)
	}
	cutAt := messages[at].CreatedAt
	cut, keep := at, -1 // keep: last event index of the kept history
	turn := -1          // the finished turn holding the message
	for i, event := range events {
		if event.Type == sessionevents.TypeTurnFinished && event.ACP != nil && !event.ACP.TurnStartedAt.After(cutAt.Add(msPrecision)) &&
			(turn < 0 || !event.ACP.TurnStartedAt.Before(events[turn].ACP.TurnStartedAt)) {
			turn = i
		}
	}
	if turn >= 0 && events[turn].At.Before(cutAt) && events[turn].ACP.TurnStartedAt.Before(cutAt.Add(-msPrecision)) {
		// That turn ended before the message: the message opened a turn of its
		// own that has no finish on record, so everything up to it is history.
		keep = turn
	} else if turn >= 0 {
		turnStart := events[turn].ACP.TurnStartedAt
		for cut = 0; cut < at && messages[cut].CreatedAt.Add(msPrecision).Before(turnStart); cut++ {
		}
		for i := turn - 1; i >= 0; i-- {
			if events[i].Type == sessionevents.TypeTurnFinished {
				keep = i
				break
			}
		}
	} else {
		for i, event := range events {
			if event.At.Before(cutAt) {
				keep = i
			}
		}
	}
	point := forkPoint{messages: append([]storage.Message(nil), messages[:cut]...)}
	if keep >= 0 {
		point.events = append(point.events, events[:keep+1]...)
	}
	for _, event := range point.events {
		if id, ok := strings.CutPrefix(textRunIDOf(event), "message:"); ok && event.Type == sessionevents.TypeACPMessage {
			point.assistantID = id
		}
	}
	if len(point.messages) > 0 && point.assistantID == "" {
		return forkPoint{}, errors.New("cannot locate the agent message to fork after")
	}
	return point, nil
}

func textRunIDOf(event sessionevents.Event) string {
	if event.ACP == nil {
		return ""
	}
	return event.ACP.TextRunID
}

// forkAgentSession asks the Claude adapter to fork the thread's session after
// the assistant message and returns the new agent session id. The fork lives
// in the adapter's own transcript store, so a short-lived process does it and
// the new thread resumes it like any stored session.
func (m *Manager) forkAgentSession(ctx context.Context, session storage.Session, assistantID string) (string, error) {
	ctx, finish, err := m.beginLaunch(ctx)
	if err != nil {
		return "", err
	}
	defer finish()
	ref := session.RuntimeRef
	req, cfg, _, err := m.spawnConfig(SpawnRequest{
		ACPAgent: ref.Agent, Directory: ref.Cwd, ModelProvider: session.ModelProvider,
		Model: session.Model, StoredModel: true, ReasoningEffort: session.ReasoningEffort,
		CloudCredentialProfileID: ref.CloudCredentialProfileID,
	})
	if err != nil {
		return "", err
	}
	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ac, err := m.connectWithHandler(callCtx, req.ACPAgent, cfg, ref.Cwd, "", "", nil, nil, jsonrpc.HandlerFunc(
		func(_ context.Context, r jsonrpc.Request) (json.RawMessage, *jsonrpc.Error) {
			if r.Method == acpschema.ClientMethodSessionUpdate {
				return nil, nil
			}
			return nil, jsonrpc.MethodNotFound(r.Method)
		}))
	if err != nil {
		return "", err
	}
	defer ac.close()
	if !supportsSessionFork(ac.initRaw) {
		return "", ErrForkUnsupported
	}
	raw, err := ac.peer.Call(callCtx, "session/fork", map[string]any{
		"sessionId":             ref.SessionID,
		"cwd":                   ref.Cwd,
		"additionalDirectories": m.additionalDirectories(ac.initRaw, session),
		"mcpServers":            []json.RawMessage{},
		"_meta":                 ForkMeta(assistantID),
	})
	if err != nil {
		return "", ac.withProcessStderr(fmt.Errorf("fork agent session: %w", err))
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || resp.SessionID == "" {
		return "", fmt.Errorf("fork agent session: no session id in response")
	}
	m.closeProtocolSession(ac, acpschema.SessionID(resp.SessionID))
	return resp.SessionID, nil
}

func supportsSessionFork(initRaw json.RawMessage) bool {
	var resp struct {
		AgentCapabilities struct {
			SessionCapabilities struct {
				Fork *struct{} `json:"fork"`
			} `json:"sessionCapabilities"`
		} `json:"agentCapabilities"`
	}
	return json.Unmarshal(initRaw, &resp) == nil && resp.AgentCapabilities.SessionCapabilities.Fork != nil
}
