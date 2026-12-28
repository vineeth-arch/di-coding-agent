package chatimport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/gluonfield/jaz/protocol"
)

const maxLine = 8 << 20

type message struct {
	role  string // "user" or "assistant"
	text  string
	at    time.Time
	run   string
	phase protocol.AssistantPhase
}

type chat struct {
	title    string
	folder   string
	messages []message
	skipped  int
	excluded bool // a subagent, or a chat this app started
	known    bool // the Codex chat's own session_meta was read
}

// lines calls keep for each line of r. A line above maxLine is passed as nil.
// complete is false for a last line with no newline yet.
func lines(r io.Reader, keep func(line []byte, complete bool)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	over := false
	for {
		part, err := br.ReadSlice('\n')
		if len(buf)+len(part) > maxLine {
			over, buf = true, buf[:0]
		} else if !over {
			buf = append(buf, part...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil && err != io.EOF {
			return err
		}
		complete := err == nil
		if over {
			keep(nil, complete)
		} else if line := bytes.TrimSpace(buf); len(line) > 0 {
			keep(line, complete)
		}
		if err == io.EOF {
			return nil
		}
		buf, over = buf[:0], false
	}
}

type record struct {
	Type        string          `json:"type"`
	Timestamp   time.Time       `json:"timestamp"`
	Payload     json.RawMessage `json:"payload"` // Codex
	Cwd         string          `json:"cwd"`
	Entrypoint  string          `json:"entrypoint"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	IsSummary   bool            `json:"isCompactSummary"`
	CustomTitle string          `json:"customTitle"`
	AITitle     string          `json:"aiTitle"`
	Summary     string          `json:"summary"`
	Origin      *struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type codexPayload struct {
	Type       string          `json:"type"`
	Cwd        string          `json:"cwd"`
	Originator string          `json:"originator"`
	Source     json.RawMessage `json:"source"`
	Thread     string          `json:"thread_source"`
	Message    string          `json:"message"` // older Codex
	Item       struct {
		Type    string                  `json:"type"`
		ID      string                  `json:"id"`
		Phase   protocol.AssistantPhase `json:"phase"`
		Content json.RawMessage         `json:"content"`
	} `json:"item"`
}

// text joins the text blocks of a content that is a string or a block list.
func text(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var out []string
	for _, block := range blocks {
		if strings.EqualFold(block.Type, "text") && block.Text != "" {
			out = append(out, block.Text)
		}
	}
	return strings.Join(out, "\n\n")
}

var injectedBlocks = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>|<ide_opened_file>.*?</ide_opened_file>|<ide_selection>.*?</ide_selection>`)

var injectedStarts = []string{
	"<local-command-", "<command-name>", "<command-message>", "<task-notification>", "<bash-",
	"<environment_context>", "<send_user_message_question_reply>", "[Request interrupted", "Caveat:",
}

// typed is the part of a user message the person wrote.
func typed(s string) string {
	s = strings.TrimSpace(injectedBlocks.ReplaceAllString(s, ""))
	for _, start := range injectedStarts {
		if strings.HasPrefix(s, start) {
			return ""
		}
	}
	return s
}

// parse reads a chat file of agent. It stops reading after limit bytes.
func parse(agent string, r io.Reader, limit int64) (chat, error) {
	var c chat
	var custom, generated string
	add := func(m message) {
		if m.role == "user" {
			m.text = typed(m.text)
		} else {
			m.text = strings.TrimSpace(m.text)
		}
		if m.text == "" {
			return
		}
		if n := len(c.messages); n > 0 {
			last := &c.messages[n-1]
			if last.role == m.role && m.run != "" && last.run == m.run {
				last.text += "\n\n" + m.text
				return
			}
		}
		c.messages = append(c.messages, m)
	}
	err := lines(io.LimitReader(r, limit), func(line []byte, complete bool) {
		var rec record
		if line == nil {
			c.skipped++
			return
		}
		if err := json.Unmarshal(line, &rec); err != nil {
			// A half line is a chat still being written.
			if complete {
				c.skipped++
			}
			return
		}
		if agent == agentCodex {
			c.codex(rec, add)
			return
		}
		custom, generated = first(rec.CustomTitle, custom), first(rec.AITitle, rec.Summary, generated)
		if rec.Type != "user" && rec.Type != "assistant" {
			return
		}
		c.folder = first(c.folder, rec.Cwd)
		// The Agent SDK is how this app runs Claude.
		c.excluded = c.excluded || rec.IsSidechain || rec.Entrypoint == "sdk-ts"
		if rec.IsSidechain || rec.IsMeta || rec.IsSummary || rec.Origin != nil && rec.Origin.Kind != "human" {
			return
		}
		m := message{role: rec.Type, text: text(rec.Message.Content), at: rec.Timestamp}
		if rec.Type == "assistant" {
			m.run = rec.Message.ID
		}
		add(m)
	})
	c.title = first(custom, generated)
	if c.title == "" {
		for _, m := range c.messages {
			if m.role == "user" {
				c.title = m.text
				break
			}
		}
	}
	c.title = strings.Join(strings.Fields(c.title), " ")
	if runes := []rune(c.title); len(runes) > 80 {
		c.title = string(runes[:80]) + "..."
	}
	return c, err
}

func (c *chat) codex(rec record, add func(message)) {
	var p codexPayload
	// Other record types keep other shapes in these fields.
	_ = json.Unmarshal(rec.Payload, &p)
	switch rec.Type {
	case "session_meta":
		// The first one is the chat's own; a fork copies its parent's after it.
		if c.known {
			return
		}
		c.known = true
		c.folder = p.Cwd
		var source string
		subagent := len(p.Source) > 0 && json.Unmarshal(p.Source, &source) != nil
		c.excluded = subagent || p.Thread == "subagent" || p.Originator == "jaz"
	case "event_msg":
		switch {
		case p.Type == "user_message":
			add(message{role: "user", text: p.Message, at: rec.Timestamp})
		case p.Type == "agent_message":
			add(message{role: "assistant", text: p.Message, at: rec.Timestamp})
		case p.Type == "item_completed" && p.Item.Type == "UserMessage":
			add(message{role: "user", text: text(p.Item.Content), at: rec.Timestamp})
		case p.Type == "item_completed" && p.Item.Type == "AgentMessage":
			add(message{role: "assistant", text: text(p.Item.Content), at: rec.Timestamp, run: p.Item.ID, phase: p.Item.Phase})
		}
	}
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
