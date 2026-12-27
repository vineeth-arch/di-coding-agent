// Package chatimport copies old Claude Code and Codex chats into threads. It
// only ever reads the originals.
package chatimport

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/protocol"
)

type Store interface {
	storage.SettingsStorage
	storage.PreparedThreadStore
	LoadSession(id string) (storage.Session, error)
	AppendMessageRecords(id string, records ...storage.Message) error
	AppendSessionEvents(id string, events ...sessionevents.Event) error
	CompleteSession(id string, completedAt time.Time) error
	PatchThreadUserState(id string, patch storage.ThreadUserStatePatch) (storage.ThreadUserState, error)
	DeleteThread(id string) error
}

const (
	agentClaude = "claude"
	agentCodex  = "codex"
	namespace   = "chat_import"
	// listRead bounds what the list reads of each file.
	listRead = 1 << 20
	pageSize = 50
)

var ErrUnknownChat = errors.New("unknown chat")

type Service struct {
	home  string
	store Store

	importing sync.Mutex
	mu        sync.Mutex
	cache     map[string]summary
}

// NewService reads chats below home, the person's home folder.
func NewService(home string, store Store) *Service {
	return &Service{home: home, store: store, cache: map[string]summary{}}
}

type Chat struct {
	ID       string
	Agent    string
	Title    string
	Folder   string
	Date     time.Time
	Messages int
	// More marks a chat too long to count in full.
	More     bool
	ThreadID string
}

type Result struct {
	ID           string
	ThreadID     string
	Already      bool
	SkippedLines int
	Err          error
}

type file struct {
	id, agent, root, rel string
	mod                  time.Time
	size                 int64
}

type summary struct {
	mod  time.Time
	size int64
	chat Chat
	skip bool
}

// files lists the chat files, newest first. Symlinks are not regular files and
// WalkDir does not descend into them.
func (s *Service) files() []file {
	var out []file
	for _, source := range []struct {
		agent, dir string
		depth      int
	}{{agentClaude, ".claude/projects", 2}, {agentCodex, ".codex/sessions", 0}} {
		root, err := filepath.EvalSymlinks(filepath.Join(s.home, source.dir))
		if err != nil {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || filepath.Ext(path) != ".jsonl" {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil || source.depth > 0 && strings.Count(filepath.ToSlash(rel), "/") != source.depth-1 {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			sum := sha256.Sum256([]byte(source.agent + "/" + filepath.ToSlash(rel)))
			out = append(out, file{
				id: hex.EncodeToString(sum[:16]), agent: source.agent, root: root, rel: rel,
				mod: info.ModTime(), size: info.Size(),
			})
			return nil
		})
	}
	slices.SortFunc(out, func(a, b file) int { return cmp.Or(b.mod.Compare(a.mod), cmp.Compare(a.id, b.id)) })
	return out
}

// read parses f through its root, so a path swapped for a link out of the
// folder does not open.
func read(f file, limit int64) (chat, error) {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return chat{}, err
	}
	defer root.Close()
	h, err := root.Open(f.rel)
	if err != nil {
		return chat{}, err
	}
	defer h.Close()
	if info, err := h.Stat(); err != nil || !info.Mode().IsRegular() {
		return chat{}, fmt.Errorf("not a regular file")
	}
	return parse(f.agent, h, limit)
}

func (s *Service) summarize(f file) summary {
	s.mu.Lock()
	got, ok := s.cache[f.id]
	s.mu.Unlock()
	if ok && got.size == f.size && got.mod.Equal(f.mod) {
		return got
	}
	c, err := read(f, listRead)
	more := f.size > listRead
	got = summary{
		mod: f.mod, size: f.size,
		skip: err != nil || c.excluded || len(c.messages) == 0 && !more,
		chat: Chat{ID: f.id, Agent: f.agent, Title: c.title, Folder: c.folder, Date: f.mod, Messages: len(c.messages), More: more},
	}
	s.mu.Lock()
	s.cache[f.id] = got
	s.mu.Unlock()
	return got
}

// List returns one page of chats whose title or folder has query. cursor is
// what the page before returned; next is empty on the last page.
func (s *Service) List(ctx context.Context, query, cursor string) (chats []Chat, next string, err error) {
	var after time.Time
	var afterID string
	if cursor != "" {
		nanos, id, _ := strings.Cut(cursor, ".")
		n, err := strconv.ParseInt(nanos, 10, 64)
		if err != nil {
			return nil, "", fmt.Errorf("invalid cursor")
		}
		after, afterID = time.Unix(0, n), id
	}
	query = strings.ToLower(query)
	chats = []Chat{}
	for _, f := range s.files() {
		if cursor != "" && cmp.Or(after.Compare(f.mod), cmp.Compare(f.id, afterID)) <= 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		got := s.summarize(f)
		if got.skip || !strings.Contains(strings.ToLower(got.chat.Title+"\n"+got.chat.Folder), query) {
			continue
		}
		if len(chats) == pageSize {
			last := chats[pageSize-1]
			return chats, strconv.FormatInt(last.Date.UnixNano(), 10) + "." + last.ID, nil
		}
		c := got.chat
		if m, ok := s.imported(c.ID); ok && m.Done {
			c.ThreadID = m.Thread
		}
		chats = append(chats, c)
	}
	return chats, "", nil
}

// marker records the thread made for a chat. It is written before the thread
// and marked done after it, so a half made thread is known and replaced.
type marker struct {
	Thread string `json:"thread"`
	Done   bool   `json:"done"`
}

// imported is the marker of a chat whose thread still exists.
func (s *Service) imported(id string) (marker, bool) {
	setting, err := s.store.LoadSetting(namespace, id)
	var m marker
	if err != nil || json.Unmarshal(setting.Value, &m) != nil {
		return marker{}, false
	}
	_, err = s.store.LoadSession(m.Thread)
	return m, err == nil
}

func (s *Service) mark(id string, m marker) error {
	value, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(namespace, id, value)
	return err
}

// removeHalfImports deletes the threads an earlier import did not finish.
func (s *Service) removeHalfImports() error {
	settings, err := s.store.ListSettings(namespace)
	if err != nil {
		return err
	}
	for _, setting := range settings {
		var m marker
		if json.Unmarshal(setting.Value, &m) != nil || m.Done {
			continue
		}
		if err := s.store.DeleteThread(m.Thread); err != nil && !errors.Is(err, storage.ErrSessionNotFound) {
			return err
		}
		if err := s.store.DeleteSetting(namespace, setting.Key); err != nil {
			return err
		}
	}
	return nil
}

// Import makes one thread for each chat that has none yet. An unknown ID
// refuses the whole request.
func (s *Service) Import(ctx context.Context, ids []string) ([]Result, error) {
	known := map[string]file{}
	for _, f := range s.files() {
		known[f.id] = f
	}
	for _, id := range ids {
		if _, ok := known[id]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownChat, id)
		}
	}
	// One import at a time, so two requests cannot both make a chat's thread.
	s.importing.Lock()
	defer s.importing.Unlock()
	if err := s.removeHalfImports(); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		if m, ok := s.imported(id); ok {
			results = append(results, Result{ID: id, ThreadID: m.Thread, Already: true})
			continue
		}
		results = append(results, s.create(context.WithoutCancel(ctx), known[id]))
	}
	return results, nil
}

func (s *Service) create(ctx context.Context, f file) Result {
	c, err := read(f, 1<<62)
	result := Result{ID: f.id, SkippedLines: c.skipped}
	switch {
	case err != nil:
		result.Err = err
	case c.excluded || len(c.messages) == 0:
		result.Err = errors.New("chat has no messages to import")
	default:
		result.ThreadID, result.Err = s.write(ctx, f, c)
	}
	return result
}

func (s *Service) write(ctx context.Context, f file, c chat) (id string, err error) {
	// Times only move forward, so the transcript keeps the order of the file.
	var last time.Time
	for i := range c.messages {
		at := c.messages[i].at.UTC().Truncate(time.Millisecond)
		if at.IsZero() || c.messages[i].at.IsZero() {
			at = cmp.Or(last, f.mod.UTC().Truncate(time.Millisecond))
		}
		if !at.After(last) {
			at = last.Add(time.Millisecond)
		}
		c.messages[i].at, last = at, at
	}
	started := c.messages[0].at
	defer func() {
		if err != nil && id != "" {
			_ = s.store.DeleteThread(id)
			_ = s.store.DeleteSetting(namespace, f.id)
			id = ""
		}
	}()
	_, err = s.store.CreateThread(ctx, storage.CreateSession{
		Title: c.title, TitleLocked: true, Runtime: storage.RuntimeACP, ModelProvider: f.agent,
	}, storage.ThreadCreation{}, func(session *storage.Session) error {
		id = session.ID
		// Archived until complete, so a half made thread is not listed.
		session.Archived = true
		session.CreatedAt, session.UpdatedAt, session.LastAttentionAt = started, started, started
		session.RuntimeRef = &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: f.agent, Cwd: c.folder}
		return s.mark(f.id, marker{Thread: id})
	})
	if err != nil {
		return id, err
	}
	var records []storage.Message
	var events []sessionevents.Event
	for i, m := range c.messages {
		if m.role == "user" {
			records = append(records, storage.Message{Role: m.role, Content: m.text, CreatedAt: m.at, FromUser: true})
			continue
		}
		run := "message:import-" + strconv.Itoa(i)
		events = append(events, sessionevents.Event{
			SessionID: id, Type: sessionevents.TypeACPMessage, Content: m.text, At: m.at, ProjectionKey: run,
			ACP: &sessionevents.ACPEvent{ID: id, Agent: f.agent, TextRunID: run, AssistantPhase: cmp.Or(m.phase, protocol.PhaseFinalAnswer)},
		})
	}
	// A silent agent switch: the next turn starts a new native session, which
	// is given this history, and the original is never resumed or written.
	events = append(events, sessionevents.Event{
		SessionID: id, Type: sessionevents.TypeAgentSwitch, At: last.Add(time.Millisecond),
		ACP: &sessionevents.ACPEvent{ID: id, Agent: f.agent, Origin: "user_model_change"},
	})
	if err := s.store.AppendMessageRecords(id, records...); err != nil {
		return id, err
	}
	if err := s.store.AppendSessionEvents(id, events...); err != nil {
		return id, err
	}
	// Appends stamp the thread with now; this puts the chat's own date back.
	if err := s.store.CompleteSession(id, last); err != nil {
		return id, err
	}
	// Done before it is visible: a thread the person can use is never taken for
	// a half made one and deleted.
	if err := s.mark(f.id, marker{Thread: id, Done: true}); err != nil {
		return id, err
	}
	no := false
	_, err = s.store.PatchThreadUserState(id, storage.ThreadUserStatePatch{Archived: &no, Unread: &no})
	return id, err
}
