package acp

import (
	"context"
	"time"
)

// refreshStatusLine reruns the user's Claude statusLine command (throttled by
// the job's runner) off the caller's goroutine and publishes the result as
// AgentSession.StatusLine. A call the throttle held back schedules one
// trailing run, so the last refresh always sees the final state. With no
// command configured an earlier status line is cleared.
func (m *Manager) refreshStatusLine(job *jobState) {
	if StatusLineCommand() == "" {
		m.setStatusLine(job, "")
		return
	}
	// Admission keeps Close waiting for the command and refuses it once Close
	// has begun, so nothing publishes after shutdown.
	ctx, finish, err := m.beginLaunch(context.Background())
	if err != nil {
		return
	}
	job.mu.RLock()
	model, name := job.Model, job.Model
	for _, option := range job.agentSession.ConfigOptions {
		if option.Category != "model" || option.CurrentValue == "" {
			continue
		}
		model, name = option.CurrentValue, option.CurrentValue
		for _, value := range option.Options {
			if value.Value == model {
				name = value.Name
			}
		}
	}
	in := NewStatusLineInput(job.ACPSession, job.Cwd, "", model, name)
	job.mu.RUnlock()
	go func() {
		defer finish()
		out, wait := job.statusLine.Run(ctx, in)
		m.setStatusLine(job, out)
		if wait > 0 && job.statusRetry.CompareAndSwap(false, true) {
			time.AfterFunc(wait+10*time.Millisecond, func() {
				job.statusRetry.Store(false)
				m.refreshStatusLine(job)
			})
		}
	}()
}

func (m *Manager) setStatusLine(job *jobState, out string) {
	job.mu.Lock()
	changed := job.agentSession.StatusLine != out
	job.agentSession.StatusLine = out
	job.mu.Unlock()
	if changed {
		m.publishAgentSession(job)
	}
}
