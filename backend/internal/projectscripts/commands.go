package projectscripts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	savedSettings    = "project_scripts"
	approvalSettings = "project_scripts_approvals"
	commandsFile     = ".dicoding/commands.json"
	maxFile          = 1 << 20
	maxRepoCommand   = 1000
)

var (
	ErrRefused        = errors.New("cannot run commands here")
	ErrUnknownCommand = errors.New("no such command")
)

// ApprovalError refuses a command whose exact text the person has not approved.
type ApprovalError struct{ Folder, Text string }

func (e *ApprovalError) Error() string { return "this command needs your approval" }

// Saved is what the person typed, and the shape of .dicoding/commands.json.
type Saved struct {
	Setup string            `json:"setup,omitempty"`
	Dev   map[string]string `json:"dev,omitempty"`
}

// Command is one runnable command. ID is "setup" or "dev:<name>"; Text is what
// an approval covers.
type Command struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	Command  string `json:"command"`
	Text     string `json:"text"`
	Approved bool   `json:"approved"`
}

type Overview struct {
	Folder   string    `json:"folder"`
	Saved    Saved     `json:"saved"`
	Commands []Command `json:"commands"`
	Runs     []Run     `json:"runs"`
	Warnings []string  `json:"warnings,omitempty"`
}

type place struct {
	folder string
	// top is the checkout holding folder; root is what approvals and saved
	// commands belong to, one for a repository and its linked worktrees.
	top, root string
}

// locate resolves the thread's folder; folder may name one of its others.
func (s *Service) locate(ctx context.Context, sessionID, folder string) (place, error) {
	session, err := s.store.LoadSession(sessionID)
	if err != nil {
		return place{}, err
	}
	if session.Backend == "cloud" {
		return place{}, fmt.Errorf("%w: this is a cloud thread", ErrRefused)
	}
	ref := session.RuntimeRef
	if ref == nil || ref.Cwd == "" {
		return place{}, fmt.Errorf("%w: this thread has no folder", ErrRefused)
	}
	if folder == "" {
		folder = ref.Cwd
	}
	folder = filepath.Clean(folder)
	own := func(d storage.RuntimeDirectory) bool { return filepath.Clean(d.Cwd) == folder }
	if folder != filepath.Clean(ref.Cwd) && !slices.ContainsFunc(ref.AdditionalDirectories, own) {
		return place{}, fmt.Errorf("%w: %s is not a folder of this thread", ErrRefused, folder)
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return place{}, fmt.Errorf("%w: the folder %s does not exist", ErrRefused, folder)
	}
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return place{}, err
	}
	p := place{folder: folder, top: resolved, root: resolved}
	if top := git(ctx, resolved, "rev-parse", "--show-toplevel"); top != "" {
		p.top, p.root = top, top
		// The repository must list this checkout itself: a .git file alone can
		// point anywhere.
		list := strings.Split(git(ctx, resolved, "worktree", "list", "--porcelain"), "\n")
		if slices.Contains(list, "worktree "+top) {
			p.root = strings.TrimPrefix(list[0], "worktree ")
		}
	}
	return p, nil
}

func git(ctx context.Context, dir string, args ...string) string {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (s *Service) load(namespace, key string, into any) error {
	setting, err := s.store.LoadSetting(namespace, key)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(setting.Value, into)
}

func (s *Service) save(namespace, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(namespace, key, raw)
	return err
}

// readJSON reads a repository file; a missing one is not an error.
func readJSON(path string, into any) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(io.LimitReader(f, maxFile)).Decode(into)
}

func packageManager(p place) string {
	for dir := p.resolved(); ; dir = filepath.Dir(dir) {
		for _, lock := range [][2]string{{"bun.lock", "bun"}, {"bun.lockb", "bun"}, {"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"package-lock.json", "npm"}} {
			if _, err := os.Stat(filepath.Join(dir, lock[0])); err == nil {
				return lock[1]
			}
		}
		if dir == p.top || dir == filepath.Dir(dir) {
			return "npm"
		}
	}
}

func (p place) resolved() string {
	if dir, err := filepath.EvalSymlinks(p.folder); err == nil {
		return dir
	}
	return p.folder
}

// commands lists what can run in p: saved commands win over the repository's
// commands file, which wins over package.json.
func (s *Service) commands(p place) (saved Saved, list []Command, warnings []string, err error) {
	if err := s.load(savedSettings, p.root, &saved); err != nil {
		return saved, nil, nil, err
	}
	var approved []string
	if err := s.load(approvalSettings, p.root, &approved); err != nil {
		return saved, nil, nil, err
	}
	found := map[string]Command{}
	add := func(id, source, command, text string) {
		if command == "" {
			return
		}
		name := strings.TrimPrefix(id, "dev:")
		if source != "saved" && !plain(id, command, text) {
			warnings = append(warnings, fmt.Sprintf("%s: the command %q is hidden because it is too long or has invisible characters", source, name))
			return
		}
		found[id] = Command{ID: id, Name: name, Source: source, Command: command, Text: text, Approved: slices.Contains(approved, text)}
	}

	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := readJSON(filepath.Join(p.folder, "package.json"), &pkg); err != nil {
		warnings = append(warnings, "package.json could not be read: "+err.Error())
	}
	for _, name := range []string{"dev", "start"} {
		if pkg.Scripts[name] == "" {
			continue
		}
		command := packageManager(p) + " run " + name
		// The package manager runs the pre and post scripts too.
		text := command
		for _, script := range []string{"pre" + name, name, "post" + name} {
			if body := pkg.Scripts[script]; body != "" {
				text += "\n" + script + ": " + body
			}
		}
		add("dev:"+name, "package.json", command, text)
	}

	var file Saved
	if err := readJSON(filepath.Join(p.folder, commandsFile), &file); err != nil {
		warnings = append(warnings, commandsFile+" could not be read: "+err.Error())
		file = Saved{}
	}
	for _, from := range []struct {
		source string
		Saved
	}{{commandsFile, file}, {"saved", saved}} {
		add("setup", from.source, from.Setup, from.Setup)
		for name, command := range from.Dev {
			add("dev:"+name, from.source, command, command)
		}
	}

	list = []Command{}
	if setup, ok := found["setup"]; ok {
		list = append(list, setup)
		delete(found, "setup")
	}
	for _, id := range slices.Sorted(maps.Keys(found)) {
		list = append(list, found[id])
	}
	return saved, list, warnings, nil
}

// plain reports that a repository's command can be read in full where the person
// approves it: no invisible characters, and no length that pushes part of it out
// of sight. The lines of a package.json text are checked one by one.
func plain(id, command, text string) bool {
	hidden := func(r rune) bool { return !unicode.IsPrint(r) }
	if strings.ContainsFunc(id+command, hidden) || len(text) > maxRepoCommand {
		return false
	}
	return !strings.ContainsFunc(strings.ReplaceAll(text, "\n", ""), hidden) && !strings.Contains(text, "\n\n")
}

func (s *Service) command(ctx context.Context, sessionID, folder, id string) (place, Command, error) {
	p, err := s.locate(ctx, sessionID, folder)
	if err != nil {
		return p, Command{}, err
	}
	_, list, _, err := s.commands(p)
	if err != nil {
		return p, Command{}, err
	}
	i := slices.IndexFunc(list, func(c Command) bool { return c.ID == id })
	if i < 0 {
		return p, Command{}, ErrUnknownCommand
	}
	return p, list[i], nil
}

func (s *Service) Overview(ctx context.Context, sessionID, folder string) (Overview, error) {
	p, err := s.locate(ctx, sessionID, folder)
	if err != nil {
		return Overview{}, err
	}
	saved, list, warnings, err := s.commands(p)
	if err != nil {
		return Overview{}, err
	}
	return Overview{Folder: p.folder, Saved: saved, Commands: list, Runs: s.runsIn(p.folder), Warnings: warnings}, nil
}

// Save stores the person's own commands. It approves nothing.
func (s *Service) Save(ctx context.Context, sessionID, folder string, saved Saved) error {
	p, err := s.locate(ctx, sessionID, folder)
	if err != nil {
		return err
	}
	return s.save(savedSettings, p.root, saved)
}

// Approve records the person's approval of text, which must be what the command
// reads now.
func (s *Service) Approve(ctx context.Context, sessionID, folder, id, text string) error {
	p, command, err := s.command(ctx, sessionID, folder, id)
	if err != nil {
		return err
	}
	if command.Text != text {
		return &ApprovalError{Folder: p.folder, Text: command.Text}
	}
	s.approving.Lock()
	defer s.approving.Unlock()
	var approved []string
	if err := s.load(approvalSettings, p.root, &approved); err != nil {
		return err
	}
	if slices.Contains(approved, text) {
		return nil
	}
	return s.save(approvalSettings, p.root, append(approved, text))
}
