package acp_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// answered reports whether the thread's own agent has finished a turn.
func (p *jazProcess) answered(thread string) bool {
	session := p.session(thread)
	return session.Status == storage.StatusIdle && session.Turn == nil && session.RuntimeRef.SessionID != ""
}

func TestStoppingATurnWhoseAgentIsStillStartingEndsIt(t *testing.T) {
	for _, entry := range []string{"new thread", "stored thread"} {
		t.Run(entry, func(t *testing.T) {
			jaz := startingJaz(t, map[string]string{})
			dir, release := held(t)
			req := acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "held", Directory: dir}
			request := jaz.chatHTTP()
			var id string
			if entry == "new thread" {
				job, err := jaz.manager.Start(jaz.ctx, req, storage.QueuedMessage{Text: "never run this", SentAt: time.Now()})
				if err != nil {
					t.Fatal(err)
				}
				id = job.ID
			} else {
				session, err := jaz.manager.CreateSession(jaz.ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				id = session.ID
				request("POST", "/v1/threads/"+id+"/turns", `{"text":"never run this","client_request_id":"held"}`, http.StatusCreated)
			}
			jaz.eventually("the held process starting", func() bool { return jaz.starts() == 1 })

			var result struct {
				Canceled bool `json:"canceled"`
			}
			if err := json.Unmarshal(request("POST", "/v1/threads/"+id+"/cancel", "", http.StatusOK), &result); err != nil || !result.Canceled {
				t.Fatalf("stop while starting = %+v (%v), want canceled", result, err)
			}
			jaz.eventually("the stopped turn to end", func() bool {
				session := jaz.session(id)
				return session.Status == storage.StatusIdle && session.Turn == nil
			})
			release()
			request("POST", "/v1/threads/"+id+"/turns", `{"text":"run this one","client_request_id":"next"}`, http.StatusCreated)
			jaz.eventually("the next message to be answered", func() bool { return jaz.answered(id) })
			if entry == "stored thread" {
				if history := request("GET", "/v1/threads/"+id+"/messages", "", http.StatusOK); !strings.Contains(string(history), "never run this") {
					t.Fatalf("the stopped message left the history: %s", history)
				}
			}
			// The helper that names a thread quotes the message; the thread's agent must not get it.
			raw, err := os.ReadFile(filepath.Join(jaz.root, "requests.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			ran := map[string]bool{}
			for line := range strings.Lines(string(raw)) {
				for _, text := range []string{"never run this", "run this one"} {
					if strings.Contains(line, `"session/prompt"`) && strings.Contains(line, text) && !strings.Contains(line, "title") {
						ran[text] = true
					}
				}
			}
			if ran["never run this"] || !ran["run this one"] {
				t.Fatalf("messages the agent ran = %v, want only the second", ran)
			}
		})
	}
}

func TestAnAgentThatNeverAnswersFailsItsTurn(t *testing.T) {
	acp.SetAgentAnswerLimit(t, 300*time.Millisecond)
	jaz := startingJaz(t, map[string]string{})
	dir, release := held(t)
	job, err := jaz.manager.Start(jaz.ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "held", Directory: dir}, storage.NewInternalQueuedMessage("hello"))
	if err != nil {
		t.Fatal(err)
	}
	jaz.eventually("the silent agent to fail its turn", func() bool {
		session := jaz.session(job.ID)
		return session.Status == storage.StatusError && strings.Contains(session.Error, "did not answer")
	})
	// The error tells the user to send again, so that must work.
	acp.SetAgentAnswerLimit(t, time.Minute)
	release()
	jaz.chatHTTP()("POST", "/v1/threads/"+job.ID+"/turns", `{"text":"try again","client_request_id":"again"}`, http.StatusCreated)
	jaz.eventually("the retry to be answered", func() bool { return jaz.answered(job.ID) })
}
