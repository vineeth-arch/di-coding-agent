package acp_test

import (
	"context"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
)

// A reader that sees a turn finished must also find its whole answer stored,
// though answer text is buffered before it is written.
func TestTheAnswerIsStoredBeforeTheTurnFinishes(t *testing.T) {
	store, root := newTestStore(t)
	jaz := startJaz(t, testContext(t), store, root, map[string]string{})
	thread, err := jaz.manager.CreateSession(jaz.ctx, acp.SpawnRequest{Slug: "chat", Directory: jaz.root})
	if err != nil {
		t.Fatal(err)
	}
	stored := make(chan string, 1)
	finish := jaz.manager.TurnFinished
	jaz.manager.TurnFinished = func(ctx context.Context, job acp.Job) {
		var answer string
		events, _ := store.LoadSessionEvents(job.ID)
		for _, event := range events {
			if event.Type == sessionevents.TypeACPMessage {
				answer += event.Content
			}
		}
		select {
		case stored <- answer:
		default:
		}
		finish(ctx, job)
	}
	if _, err := jaz.manager.Send(jaz.ctx, acp.SendRequest{Session: thread.ID, Message: "hello", Completion: acp.CompletionAsync}); err != nil {
		t.Fatal(err)
	}
	if answer := <-stored; !strings.Contains(answer, "hello from fake agent") {
		t.Fatalf("answer stored when the turn finished = %q", answer)
	}
}
