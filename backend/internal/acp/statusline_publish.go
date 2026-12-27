package acp

import "context"

// refreshStatusLine reruns the user's Claude statusLine command (throttled by
// the job's runner) off the caller's goroutine and publishes the result as
// AgentSession.StatusLine. No command configured means nothing happens.
func (m *Manager) refreshStatusLine(job *jobState) {
	if StatusLineCommand() == "" {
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
		out := job.statusLine.Run(ctx, in)
		job.mu.Lock()
		changed := job.agentSession.StatusLine != out
		job.agentSession.StatusLine = out
		job.mu.Unlock()
		if changed {
			m.publishAgentSession(job)
		}
	}()
}
