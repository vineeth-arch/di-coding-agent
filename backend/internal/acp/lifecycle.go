package acp

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/acp-transport/jsonrpc"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/subprocess"
)

type agentProcess struct {
	mcpProcess
	cloudOAuth cloudOAuthLease
	conn       *promptTrackingConn
	peer       *jsonrpc.Peer
	cancel     context.CancelFunc
	closed     <-chan struct{}
	stderr     *processStderrTail
	serveErr   error
	serveDone  chan struct{}
}

type cloudOAuthLease struct {
	workspaceID string
	profileID   string
	version     int64
	expiresAt   time.Time
}

func newAgentProcess(ac *agentConn) *agentProcess {
	return &agentProcess{
		mcpProcess: ac.mcpProcess,
		cloudOAuth: ac.cloudOAuth,
		conn:       ac.promptTracker,
		peer:       ac.peer,
		cancel:     ac.cancel,
		closed:     ac.closed,
		stderr:     ac.stderr,
		serveDone:  make(chan struct{}),
	}
}

func (p *agentProcess) close() {
	if p.peer != nil {
		_ = p.peer.Close()
	}
	if p.conn != nil {
		_ = p.conn.Close()
	}
	if p.cancel != nil {
		p.cancel()
	}
	if p.stderr != nil {
		<-p.stderr.done
	}
}

const (
	closeTimeout = 13 * time.Second
	// A cancelled launch still gives its agent the full exit grace.
	launchCloseTimeout = 7 * time.Second
)

func (m *Manager) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	m.CloseContext(ctx)
}

// Await reports whether done closed before ctx ended, and logs the shutdown
// step that was cut off when it did not.
func Await(ctx context.Context, logger *log.Logger, step string, done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
	}
	select {
	case <-done:
		return true
	case <-ctx.Done():
		logger.Error("shutdown step cut off", "step", step)
		return false
	}
}

func waited(wait func()) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		wait()
	}()
	return done
}

// Drain refuses every new turn and launch from now on, so nothing starts, and
// no queued prompt runs, once shutdown has begun.
func (m *Manager) Drain() {
	m.admission.Lock()
	m.closed = true
	m.admission.Unlock()
}

// CloseContext is Close, giving up on whatever is still running when ctx ends.
func (m *Manager) CloseContext(ctx context.Context) {
	m.Drain()
	m.stopLaunches()
	launchCtx, cancelLaunchWait := context.WithTimeout(ctx, launchCloseTimeout)
	Await(launchCtx, m.log, "agents still starting", waited(m.launches.Wait))
	cancelLaunchWait()
	m.mu.Lock()
	processes := make([]*agentProcess, 0, len(m.processes))
	for _, process := range m.processes {
		processes = append(processes, process)
	}
	jobs := make([]*jobState, 0, len(m.jobsByID))
	for _, job := range m.jobsByID {
		jobs = append(jobs, job)
	}
	m.processes = map[string]*agentProcess{}
	m.turnReaders = map[string]int{}
	m.pendingDiscard = map[string]*jobState{}
	m.mu.Unlock()

	stopping := make([]bool, len(jobs))
	turns := make([]<-chan struct{}, len(jobs))
	activeTurns := 0
	for i, job := range jobs {
		stopping[i], turns[i] = job.requestShutdown()
		if cancel := job.turnCancel(); cancel != nil {
			cancel()
		}
		if stopping[i] {
			activeTurns++
			snapshot := job.Snapshot()
			m.log.Info(
				"acp manager shutdown stopping turn",
				"session", snapshot.ID,
				"agent", snapshot.ACPAgent,
				"state", snapshot.State,
				"operation", snapshot.ActiveOperation,
			)
		}
	}
	m.log.Info("acp manager closing", "jobs", len(jobs), "active_turns", activeTurns, "processes", len(processes))
	// Listed while the agents live: a child in its own group is found only
	// through its parent.
	var children []subprocess.Process
	for _, process := range processes {
		if process.stderr != nil && process.stderr.pid > 0 {
			children = append(children, subprocess.Recorded(m.processRecords(), process.stderr.pid)...)
			children = append(children, subprocess.Tree(process.stderr.pid)...)
		}
	}
	var closing sync.WaitGroup
	for _, process := range processes {
		closing.Go(process.close)
	}
	Await(ctx, m.log, "agent processes", waited(closing.Wait))
	if ended := subprocess.End(children, 500*time.Millisecond); ended > 0 {
		m.log.Warn("ended processes that agents left running", "count", ended)
	}
	for i, job := range jobs {
		if turns[i] != nil {
			Await(ctx, m.log, "turn of "+job.ID, turns[i])
		}
		if stopping[i] && job.Snapshot().StopReason == StopReasonServerShutdown {
			if err := m.store.UpdateSessionStatus(job.ID, storage.StatusInterrupted, "", time.Time{}); err != nil {
				m.log.Error("mark shutdown turn interrupted", "session", job.ID, "error", err)
			}
		}
		m.withACPTranscriptBarrier(job.eventView(), nil)
		m.disconnectAgentWork(job)
		m.transcriptBuffers.delete(job.ID)
	}
}

func (m *Manager) processRecords() string {
	return filepath.Join(m.cfg.Root, "agent-processes")
}

// SweepLeftoverAgents ends agent processes, and what they started, that a killed
// backend left running. Call it before anything launches, while the storage
// lock keeps every other backend off this root.
func (m *Manager) SweepLeftoverAgents() {
	if m.cfg.Root == "" {
		return
	}
	if ended := subprocess.Sweep(m.processRecords()); ended > 0 {
		m.log.Warn("ended processes left by the previous backend", "count", ended)
	}
}

// acquireSessionProcess returns the session's job with a live process, held
// from being stopped as idle until the job's release.
func (m *Manager) acquireSessionProcess(ctx context.Context, job *jobState) (*jobState, error) {
	for {
		m.mu.RLock()
		current := m.jobsByID[job.ID]
		process := m.processes[job.ID]
		var serveErr error
		if process != nil {
			serveErr = process.serveErr
		}
		m.mu.RUnlock()
		if current != nil && current != job {
			job = current
			continue
		}
		if current == job && process != nil {
			rejected := job.claudeAuthFailed()
			oauth := process.cloudOAuth
			if oauth.version > 0 && (rejected || !oauth.expiresAt.IsZero() && !time.Now().Before(oauth.expiresAt)) &&
				!m.subagentsRunning(job) && !m.hasLivePermissionWaiter(job.ID) {
				job.retire()
			}
			if serveErr == nil && (!rejected || oauth.version > 0) {
				m.retireStaleCatalog(job, process)
				if job.lease() {
					return job, nil
				}
			}
		}
		if serveErr != nil && job.turnDone() != nil {
			return nil, serveErr
		}
		var err error
		job, err = m.restart(ctx, job)
		if err != nil {
			return nil, err
		}
	}
}

func (m *Manager) sessionPeer(job *jobState) *jsonrpc.Peer {
	job.mu.RLock()
	retired := job.retired
	job.mu.RUnlock()
	if retired {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if process := m.processes[job.ID]; m.jobsByID[job.ID] == job && process != nil {
		return process.peer
	}
	return nil
}

func (m *Manager) teardown(id string) {
	if job := m.jobByID(id); job != nil {
		m.withACPTranscriptBarrier(job.eventView(), nil)
	}
	m.transcriptBuffers.delete(id)
	m.projectionMu.Lock()
	delete(m.projections, id)
	m.projectionMu.Unlock()
	m.mu.Lock()
	job := m.jobsByID[id]
	process := m.processes[id]
	delete(m.jobsByID, id)
	delete(m.processes, id)
	delete(m.pendingDiscard, id)
	if job != nil {
		delete(m.jobsBySlug, job.Slug)
		delete(m.jobsByACP, job.ACPSession)
	}
	m.mu.Unlock()
	if process != nil {
		process.close()
	}
	if job != nil {
		m.disconnectAgentWork(job)
	}
}

func (m *Manager) disconnectAgentWork(job *jobState) {
	m.disconnectBackgroundTasks(job)
	m.interruptProviderSubagents(job)
}

func (m *Manager) addJob(job *jobState, process *agentProcess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobsByID[job.ID] = job
	m.jobsBySlug[job.Slug] = job
	if job.ACPSession != "" {
		m.jobsByACP[job.ACPSession] = job
	}
	if process != nil {
		m.processes[job.ID] = process
	}
}

func (m *Manager) peer(id string) *jsonrpc.Peer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if process := m.processes[id]; process != nil {
		return process.peer
	}
	return nil
}

func (m *Manager) setServeErr(peer *jsonrpc.Peer, err error) {
	id, process := m.processByPeer(peer)
	if process == nil {
		return
	}
	m.recordServeErr(id, process, withProcessStderr(err, process.stderr))
}

func (m *Manager) recordServeErr(id string, process *agentProcess, err error) error {
	var job *jobState
	m.mu.Lock()
	if m.processes[id] != process {
		m.mu.Unlock()
		return err
	}
	if process.serveErr != nil {
		err = process.serveErr
		m.mu.Unlock()
		return err
	}
	if jsonrpc.IsClosed(err) {
		err = fmt.Errorf("Agent connection closed unexpectedly. Continue to resume the conversation. (%w)", err)
	}
	process.serveErr = err
	close(process.serveDone)
	job = m.jobsByID[id]
	m.mu.Unlock()
	m.log.Error("acp agent connection failed", "session", id, "error", err)
	if job == nil {
		return err
	}
	m.disconnectAgentWork(job)
	job.mu.RLock()
	running := job.State == StateRunning || job.State == StateStarting
	job.mu.RUnlock()
	if running {
		return err
	}
	job.setState(StateFailed, "", err.Error())
	m.publishACPStatus(job.eventView())
	return err
}

func (m *Manager) processByPeer(peer *jsonrpc.Peer) (string, *agentProcess) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for candidateID, candidate := range m.processes {
		if candidate.peer == peer {
			return candidateID, candidate
		}
	}
	return "", nil
}

func (m *Manager) waitServeErr(peer *jsonrpc.Peer, fallback error) error {
	id, process := m.processByPeer(peer)
	if process == nil {
		return fallback
	}
	select {
	case <-process.serveDone:
	case <-time.After(100 * time.Millisecond):
		return m.recordServeErr(id, process, withProcessStderr(fallback, process.stderr))
	}
	m.mu.RLock()
	err := process.serveErr
	m.mu.RUnlock()
	if err != nil {
		return err
	}
	return fallback
}

func (m *Manager) serveErr(id string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if process := m.processes[id]; process != nil {
		return process.serveErr
	}
	return nil
}
