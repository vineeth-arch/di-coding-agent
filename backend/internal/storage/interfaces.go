package storage

import (
	"context"
	"errors"
	"time"

	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
)

type SessionStore interface {
	SessionGoalStore
	NewSessionID() string
	CreateSession(input CreateSession) (Session, error)
	EnsureSession(id string) error
	LoadSession(ref string) (Session, error)
	CheckTaskAdmission(id string) error
	SaveSession(session Session) error
	UpdateSessionModel(id, model, effort string) error
	ReplaceRuntimeSessionID(id, oldID, newID string) (bool, error)
	CompleteSession(id string, completedAt time.Time) error
	FinishSessionTurn(id, status, errorMessage string, at time.Time, deliveries []TurnDelivery) error
	// QueueTurn queues a delivery and closes the commitments it delivers.
	QueueTurn(TurnDelivery) error
	// ClearBackgroundWork forgets which threads' agents held live background
	// tasks.
	ClearBackgroundWork() error
	ClaimQueuedTurn(Session, QueuedMessage) error
	// ClaimTurn starts turn on the thread unless another turn holds it, and
	// reports whether it started it.
	ClaimTurn(id string, turn Turn) (bool, error)
	SetThreadUnread(id string, unread bool) error
	TouchSessionAttention(id string) error
	SetArchived(id string, archived bool) error
	SetPinned(id string, pinned bool) error
	// SetThreadSpace files the thread under a project without changing where
	// its agent runs; an empty space removes it.
	SetThreadSpace(id, spaceID string) error
	UpdateSessionTitle(id, title string) error
	UpdateSessionTitleFromAgent(id, title string) (Session, bool, error)
	UpdateGeneratedSessionTitle(id, title string) (Session, bool, error)
	UpdateSessionStatus(id, status, errorMessage string, attentionAt time.Time) error
	ListSessions(filter SessionFilter) ([]Session, error)
	LastRootSession() (Session, error)
}

type AgentSelection struct {
	Agent, CredentialProfileID, ModelProvider, Model, ReasoningEffort string
	PreserveContext                                                   bool `json:"preserve_context,omitempty"`
	// Reverted returns a thread whose launch failed to its earlier selection,
	// even while its turn runs, and records no switch of its own.
	Reverted bool `json:"-"`
}

type AgentSwitchStore interface {
	SwitchSessionAgent(context.Context, string, AgentSelection) (sessionevents.Event, error)
}

// ThreadModelStager keeps a selection a thread switches to before its next
// turn starts. A switch clears it.
type ThreadModelStager interface {
	StageThreadModel(context.Context, string, AgentSelection) error
	ClearPendingThreadModel(context.Context, string) error
}

type SessionTranscriptReader interface {
	HasAgentTranscript(id string) (bool, error)
}

// ErrInvalidUserMark rejects a thread mark outside the known set.
var ErrInvalidUserMark = errors.New("invalid thread mark")

// ValidUserMark reports whether mark is a known thread mark; "" clears it.
func ValidUserMark(mark string) bool {
	switch mark {
	case "", "done", "in_progress", "review", "on_hold", "blocked":
		return true
	}
	return false
}

type ThreadUserStatePatch struct {
	Pinned *bool   `json:"pinned"`
	Mark   *string `json:"user_mark"`
	// SnoozedUntil is in Unix milliseconds; 0 or less ends the snooze.
	SnoozedUntil *int64 `json:"snoozed_until_ms"`
	Archived     *bool  `json:"archived"`
	Unread       *bool  `json:"unread"`
	LastReadSeq  *int64 `json:"last_read_seq"`
}

type ThreadUserState struct {
	ThreadID     string `json:"thread_id"`
	UserID       string `json:"user_id"`
	Pinned       bool   `json:"pinned"`
	Mark         string `json:"user_mark"`
	SnoozedUntil int64  `json:"snoozed_until_ms"`
	Archived     bool   `json:"archived"`
	Unread       bool   `json:"unread"`
	LastReadSeq  int64  `json:"last_read_seq"`
}

type ThreadMutations interface {
	PatchThread(id string, title, spaceID *string) (Session, error)
	DeleteThread(id string) error
	PatchThreadUserState(id string, patch ThreadUserStatePatch) (ThreadUserState, error)
}

type MessageStore interface {
	LoadMessages(id string) ([]provider.Message, error)
	SaveMessages(id string, messages []provider.Message) error
	MessageAppender
}

type MessageAppender interface {
	AppendMessages(id string, messages ...provider.Message) error
}

type MessageRecordAppender interface {
	AppendMessageRecords(id string, messages ...Message) error
}

type MessageRecordReader interface {
	LoadMessageRecords(id string) ([]Message, error)
}

type SessionEventReader interface {
	LoadSessionEvents(id string) ([]sessionevents.Event, error)
	LoadSessionEventsAfter(id string, afterSeq int64) ([]sessionevents.Event, error)
}

type SessionEventAppender interface {
	AppendSessionEvents(id string, events ...sessionevents.Event) error
}

type SessionQuestionReader interface {
	HasOpenQuestion(id string) (bool, error)
	// ListOrphanPermissionRequests returns every non-question permission_request,
	// across all threads, that no permission_response has resolved.
	ListOrphanPermissionRequests() ([]sessionevents.Event, error)
	LoadSessionQuestionEvents(id string) ([]sessionevents.Event, error)
}

type SessionEventStore interface {
	SessionQuestionReader
	SessionEventReader
	SessionEventAppender
	LoadSessionOverviewEvents(id string) ([]sessionevents.Event, error)
}

// UsageEvents returns [since, until); a zero until leaves the upper bound open.
type UsageEventStore interface {
	UsageEvents(since, until time.Time) ([]UsageEvent, error)
}

type WorkspaceUsageEventStore interface {
	UsageEventsForWorkspace(workspaceID string, since, until time.Time) ([]UsageEvent, error)
}

type FeedStore interface {
	LoadFeed() ([]FeedItem, error)
}

type WorkspaceFeedStore interface {
	LoadFeedForWorkspace(workspaceID string) ([]FeedItem, error)
}

type Store interface {
	TurnControls
	SessionStore
	SessionTranscriptReader
	MessageStore
	SessionEventStore
	SettingsStorage
	UsageEventStore
}
