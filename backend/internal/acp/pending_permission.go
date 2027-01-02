package acp

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type permissionAnswer struct {
	OptionID string
	Answers  map[string]InteractiveAnswerValue
}

type pendingPermission struct {
	sessionID      string
	request        sessionevents.ACPPermission
	prepareAnswers answerPreparer
	answer         chan permissionAnswer
	published      chan struct{}
}

type answerPreparer func(map[string]InteractiveAnswerValue) (map[string]InteractiveAnswerValue, error)

func (m *Manager) awaitPermissionAnswer(ctx context.Context, job *jobState, permission sessionevents.ACPPermission, prepare answerPreparer) permissionAnswer {
	job.mu.RLock()
	permission.SessionID = job.ID
	if job.turn != nil {
		permission.TurnStartedAt = job.turn.startedAt
	}
	job.mu.RUnlock()
	if reader, ok := m.store.(storage.MessageRecordReader); ok {
		records, err := reader.LoadMessageRecords(job.ID)
		if err == nil {
			var seq int64
			if len(records) > 0 {
				seq = records[len(records)-1].Seq
			}
			permission.AfterMessageSeq = &seq
		} else {
			m.log.Warn("read question conversation boundary", "session", job.ID, "error", err)
		}
	}
	pending := &pendingPermission{
		sessionID: job.ID, request: permission, prepareAnswers: prepare,
		answer: make(chan permissionAnswer, 1), published: make(chan struct{}),
	}
	m.permissionMu.Lock()
	if ctx.Err() != nil || job.hasQueuedPromptSuccessor() {
		m.permissionMu.Unlock()
		return permissionAnswer{}
	}
	var superseded []*pendingPermission
	if isPlanApprovalPermission(permission) {
		superseded = m.takePendingPlanApprovalsLocked(job.ID)
	}
	m.pendingPermission[permission.ID] = pending
	m.permissionMu.Unlock()
	m.cancelPendingPermissionList(superseded, "superseded")
	m.setJobPermission(job, permission)
	m.publishPermission(job, permission, "permission_request")
	close(pending.published)

	select {
	case answer := <-pending.answer:
		return answer
	case <-ctx.Done():
		m.permissionMu.Lock()
		if m.pendingPermission[permission.ID] == nil {
			m.permissionMu.Unlock()
			return <-pending.answer
		}
		if len(permission.Questions) > 0 {
			delete(m.pendingPermission, permission.ID)
			m.permissionMu.Unlock()
			m.removeJobPermission(job, permission.ID)
			return permissionAnswer{}
		}
		delete(m.pendingPermission, permission.ID)
		m.permissionMu.Unlock()
		m.removeJobPermission(job, permission.ID)
		permission.Status = "cancelled"
		permission.Origin = "unknown"
		if errors.Is(context.Cause(ctx), errNobodyAnswered) {
			permission.Origin = "timeout"
		}
		m.publishPermission(job, permission, "permission_response")
		return permissionAnswer{}
	}
}

// AwaitsAnswer reports whether a question or plan decision held open right
// now shows in sessionID's thread, its own or one a child thread surfaces
// there. Questions remain open when their original tool or turn ends.
func (m *Manager) AwaitsAnswer(sessionID string) bool {
	m.permissionMu.Lock()
	asking := make([]string, 0, len(m.pendingPermission))
	for _, pending := range m.pendingPermission {
		asking = append(asking, pending.sessionID)
	}
	m.permissionMu.Unlock()
	for _, id := range asking {
		if job := m.jobByID(id); job != nil && slices.Contains(surfaceSessionIDs(job.eventView()), sessionID) {
			return true
		}
	}
	open, err := m.store.HasOpenQuestion(sessionID)
	if err != nil {
		m.log.Error("read pending questions", "session", sessionID, "error", err)
		return false
	}
	return open
}

func (m *Manager) cancelPendingPermissions(sessionID, origin string) {
	m.permissionMu.Lock()
	pending := m.takePendingPermissionsLocked(sessionID, "")
	m.permissionMu.Unlock()
	m.cancelPendingPermissionList(pending, origin)
}

func (m *Manager) cancelPendingPermissionsForSteer(job *jobState, done chan struct{}, answering string) <-chan struct{} {
	m.permissionMu.Lock()
	pending := m.takePendingPermissionsLocked(job.ID, answering)
	var handoff <-chan struct{}
	if len(pending) > 0 {
		handoff = job.requirePromptHandoff(done)
	} else {
		handoff = job.currentPromptHandoff(done)
	}
	m.permissionMu.Unlock()
	m.cancelPendingPermissionList(pending, "user_input")
	return handoff
}

func (m *Manager) takePendingPermissionsLocked(sessionID, answering string) []*pendingPermission {
	pending := make([]*pendingPermission, 0)
	for id, candidate := range m.pendingPermission {
		if candidate.sessionID == sessionID && id != answering {
			pending = append(pending, candidate)
			delete(m.pendingPermission, id)
		}
	}
	return pending
}

func (m *Manager) cancelPendingPermissionList(pending []*pendingPermission, origin string) {
	for _, candidate := range pending {
		<-candidate.published
		if len(candidate.request.Questions) > 0 {
			if job := m.jobByID(candidate.sessionID); job != nil {
				m.removeJobPermission(job, candidate.request.ID)
			}
			candidate.answer <- permissionAnswer{}
			continue
		}
		cancelled := candidate.request
		cancelled.Status = "cancelled"
		cancelled.Origin = origin
		if job := m.jobByID(candidate.sessionID); job != nil {
			m.removeJobPermission(job, candidate.request.ID)
			m.publishPermission(job, cancelled, "permission_response")
		}
		if candidate.answer != nil {
			candidate.answer <- permissionAnswer{}
		}
	}
}

func (m *Manager) hasLivePermissionWaiter(sessionID string) bool {
	m.permissionMu.Lock()
	defer m.permissionMu.Unlock()
	for _, pending := range m.pendingPermission {
		if pending.sessionID == sessionID {
			return true
		}
	}
	return false
}

// SweepOrphanPermissions resolves, at boot, every non-question request left
// without a response by a process that died while it waited. Questions stay
// open on purpose. It returns how many requests it cancelled.
func (m *Manager) SweepOrphanPermissions() (int, error) {
	orphans, err := m.store.ListOrphanPermissionRequests()
	if err != nil {
		return 0, err
	}
	var errs []error
	swept := 0
	for _, orphan := range orphans {
		m.permissionMu.Lock()
		live := m.pendingPermission[orphan.Permission.ID] != nil
		m.permissionMu.Unlock()
		if live {
			continue
		}
		cancelled := *orphan.Permission
		cancelled.Status = "cancelled"
		cancelled.Origin = "restart"
		response := sessionevents.Event{SessionID: orphan.SessionID, Type: "permission_response", Permission: &cancelled}
		if err := m.recordAndPublishEventsDirect(orphan.SessionID, []sessionevents.Event{response}); err != nil {
			errs = append(errs, err)
			continue
		}
		swept++
	}
	return swept, errors.Join(errs...)
}

// isPlanApprovalPermission mirrors the frontend test of the same name.
func isPlanApprovalPermission(p sessionevents.ACPPermission) bool {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Content) == "" || p.VaultApproval != nil || p.VaultRequest != nil {
		return false
	}
	var allow, reject bool
	for _, option := range p.Options {
		kind := strings.ToLower(strings.TrimSpace(option.Kind))
		allow = allow || strings.HasPrefix(kind, "allow") || option.ID == "bypassPermissions" || option.ID == "auto"
		reject = reject || strings.HasPrefix(kind, "reject") || option.ID == "plan"
	}
	return allow && reject
}

func (m *Manager) takePendingPlanApprovalsLocked(sessionID string) []*pendingPermission {
	var pending []*pendingPermission
	for id, candidate := range m.pendingPermission {
		if candidate.sessionID == sessionID && isPlanApprovalPermission(candidate.request) {
			pending = append(pending, candidate)
			delete(m.pendingPermission, id)
		}
	}
	return pending
}
