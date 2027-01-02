// Package compare remembers which threads answer the same prompt with
// different models, and checks there is room for their worktrees.
package compare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/worktrees"
)

const (
	namespace   = "di.compare"
	promptRunes = 200
	spareBytes  = 5 << 30
	recent      = 10
)

var (
	ErrRefused  = errors.New("comparison refused")
	ErrNotFound = errors.New("comparison not found")
	validID     = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
)

type Choice struct {
	Agent           string `json:"agent"`
	Model           string `json:"model,omitempty"`
	ModelProvider   string `json:"model_provider,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	ThreadID        string `json:"thread_id,omitempty"`
	Error           string `json:"error,omitempty"`
	Deleted         bool   `json:"deleted,omitempty"`
}

type Comparison struct {
	ID           string    `json:"id"`
	Prompt       string    `json:"prompt"`
	Choices      []Choice  `json:"choices"`
	KeptThreadID string    `json:"kept_thread_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type Service struct {
	store Store
	root  string
	free  func(string) (uint64, error)
	// mu guards read-modify-write of one record: its models start together.
	mu sync.Mutex
}

// NewService checks for room on the disk holding root, the app's data folder,
// where worktrees are made.
func NewService(store Store, root string) *Service {
	return &Service{store: store, root: root, free: worktrees.FreeBytes}
}

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// Create saves the record before any thread starts. Asking again with the same
// ID returns the saved record.
func (s *Service) Create(ctx context.Context, id, prompt, directory string, choices []Choice) (Comparison, error) {
	if !validID.MatchString(id) {
		return Comparison{}, refuse("invalid comparison ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, err := s.Get(id); !errors.Is(err, ErrNotFound) {
		return existing, err
	}
	if len(choices) < 2 || len(choices) > 3 {
		return Comparison{}, refuse("choose 2 or 3 models")
	}
	record := Comparison{ID: id, CreatedAt: time.Now().UTC()}
	for _, c := range choices {
		c = Choice{Agent: c.Agent, Model: c.Model, ModelProvider: c.ModelProvider, ReasoningEffort: c.ReasoningEffort}
		if c.Agent == "" {
			return Comparison{}, refuse("every choice needs an agent")
		}
		if slices.ContainsFunc(record.Choices, func(o Choice) bool {
			return o.Agent == c.Agent && o.Model == c.Model && o.ModelProvider == c.ModelProvider
		}) {
			return Comparison{}, refuse("choose different models")
		}
		record.Choices = append(record.Choices, c)
	}
	if err := s.checkRoom(ctx, directory, uint64(len(choices))); err != nil {
		return Comparison{}, err
	}
	runes := []rune(strings.TrimSpace(prompt))
	record.Prompt = string(runes[:min(len(runes), promptRunes)])
	return record, s.save(record)
}

// checkRoom refuses unless one checkout per model leaves 5 GB free.
func (s *Service) checkRoom(ctx context.Context, directory string, models uint64) error {
	if !filepath.IsAbs(directory) {
		return refuse("the project folder is missing")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", directory, "ls-tree", "-r", "-l", "-z", "--full-tree", "HEAD").Output()
	if ctx.Err() != nil {
		return refuse("measuring the project took too long")
	}
	if err != nil {
		return refuse("the project folder is not a Git repository with a commit")
	}
	var size uint64
	for entry := range strings.SplitSeq(string(out), "\x00") {
		// mode type object size<TAB>path; a submodule's size is "-".
		if fields := strings.Fields(entry); len(fields) > 3 {
			n, _ := strconv.ParseUint(fields[3], 10, 64)
			size += n
		}
	}
	free, err := s.free(s.root)
	if err != nil {
		return refuse("free disk space could not be read: %v", err)
	}
	if need := models*size + spareBytes; free < need {
		return refuse("not enough disk space. Comparing %d models needs %s free (%s for the copies and 5 GB to spare); %s is free",
			models, gb(need), gb(models*size), gb(free))
	}
	return nil
}

func gb(n uint64) string { return fmt.Sprintf("%.1f GB", float64(n)/(1<<30)) }

func (s *Service) save(record Comparison) error {
	value, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(namespace, record.ID, value)
	return err
}

func (s *Service) load(id string) (Comparison, error) {
	var record Comparison
	if !validID.MatchString(id) {
		return record, ErrNotFound
	}
	setting, err := s.store.LoadSetting(namespace, id)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return record, ErrNotFound
	}
	if err != nil {
		return record, err
	}
	return record, json.Unmarshal(setting.Value, &record)
}

// Get returns a record with the threads that no longer exist marked deleted.
func (s *Service) Get(id string) (Comparison, error) {
	record, err := s.load(id)
	for i, c := range record.Choices {
		if c.ThreadID == "" {
			continue
		}
		_, err := s.store.LoadSession(c.ThreadID)
		record.Choices[i].Deleted = errors.Is(err, storage.ErrSessionNotFound)
	}
	return record, err
}

// List returns the newest comparisons, or those holding one thread.
func (s *Service) List(threadID string) ([]Comparison, error) {
	settings, err := s.store.ListSettings(namespace)
	if err != nil {
		return nil, err
	}
	records := []Comparison{}
	for _, setting := range settings {
		var record Comparison
		if json.Unmarshal(setting.Value, &record) != nil {
			continue
		}
		if threadID == "" || slices.ContainsFunc(record.Choices, func(c Choice) bool { return c.ThreadID == threadID }) {
			records = append(records, record)
		}
	}
	slices.SortFunc(records, func(a, b Comparison) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return records[:min(len(records), recent)], nil
}

func (s *Service) update(id string, change func(*Comparison) error) (Comparison, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.load(id)
	if err != nil {
		return record, err
	}
	if err := change(&record); err != nil {
		return record, err
	}
	return record, s.save(record)
}

// SetChoice records the thread a model started, or why it did not.
func (s *Service) SetChoice(id string, index int, threadID, failure string) (Comparison, error) {
	return s.update(id, func(record *Comparison) error {
		if index < 0 || index >= len(record.Choices) {
			return refuse("no such choice")
		}
		choice := &record.Choices[index]
		if threadID != "" {
			if _, err := s.store.LoadSession(threadID); err != nil {
				return refuse("unknown thread")
			}
			choice.ThreadID, choice.Error = threadID, ""
			return nil
		}
		choice.Error = failure
		return nil
	})
}

// Keep marks which thread the person kept.
func (s *Service) Keep(id, threadID string) (Comparison, error) {
	return s.update(id, func(record *Comparison) error {
		if threadID == "" || !slices.ContainsFunc(record.Choices, func(c Choice) bool { return c.ThreadID == threadID }) {
			return refuse("that thread is not part of this comparison")
		}
		record.KeptThreadID = threadID
		return nil
	})
}
