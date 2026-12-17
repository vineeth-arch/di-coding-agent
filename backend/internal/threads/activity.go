package threads

import (
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// SessionActivity summarizes a whole thread for the Overview sidebar. It is
// computed per request from every stored record and event, never from the
// paginated message window the client happens to hold.
type SessionActivity struct {
	Plans          []ActivityPlan `json:"plans"`
	Plugins        []ActivityUse  `json:"plugins"`
	Tools          []ActivityUse  `json:"tools"`
	StoppedReason  string         `json:"stopped_reason,omitempty"`
	PlansCompacted bool           `json:"plans_compacted,omitempty"`
}

type ActivityPlan struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Markdown  string    `json:"markdown"`
	Done      int       `json:"done"`
	Total     int       `json:"total"`
	CreatedAt time.Time `json:"created_at"`
}

type ActivityUse struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // tool | skill | mcp
	Count  int    `json:"count"`
	Failed int    `json:"failed,omitempty"`
}

// BuildActivity derives plans, plugins and tools. Lane B implements it.
func BuildActivity(records []storage.Message, events []sessionevents.Event) SessionActivity {
	return SessionActivity{Plans: []ActivityPlan{}, Plugins: []ActivityUse{}, Tools: []ActivityUse{}}
}

// TranscriptMarkdown renders the whole thread as redacted markdown. Lane B implements it.
func TranscriptMarkdown(session storage.Session, records []storage.Message, running bool) string {
	return ""
}
