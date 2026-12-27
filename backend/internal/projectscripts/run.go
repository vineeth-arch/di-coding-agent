package projectscripts

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/processenv"
	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/shellcmd"
	"github.com/gluonfield/jaz/backend/internal/subprocess"
)

const (
	maxRunning   = 8
	outputBytes  = 256 << 10
	tailBytes    = 2 << 10
	maxAddresses = 8
	stopGrace    = 5 * time.Second
)

var (
	ErrTooMany = errors.New("8 commands are already running; stop one first")
	// A process that detached itself can hold on to the command's output.
	errStillRunning = errors.New("part of this command detached itself and is still running")
)

var (
	ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// The byte after the port shows the number is complete.
	loopbackURL = regexp.MustCompile(`(https?://(?:localhost|127\.0\.0\.1|\[::1\]):[0-9]{1,5})[^0-9]`)
)

// Run is one command as it runs, or how it last ended.
type Run struct {
	ID        string    `json:"id"`
	Folder    string    `json:"folder"`
	Command   string    `json:"command"`
	StartedAt time.Time `json:"started_at"`
	Status    string    `json:"status"` // running, exited, failed or stopped
	ExitCode  int       `json:"exit_code,omitempty"`
	Addresses []string  `json:"addresses,omitempty"`
	Tail      string    `json:"tail,omitempty"`
}

type process struct {
	info Run // ID, Folder, Command and StartedAt never change
	cmd  *exec.Cmd
	sup  *subprocess.Supervisor
	done chan struct{}

	mu        sync.Mutex
	out       []byte
	cut       bool
	stopped   bool
	exit      int
	addresses []string
}

func (p *process) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.out = append(p.out, b...)
	recent := p.out[max(0, len(p.out)-len(b)-200):]
	for _, m := range loopbackURL.FindAllSubmatch(ansi.ReplaceAll(recent, nil), -1) {
		if url := string(m[1]); len(p.addresses) < maxAddresses && !slices.Contains(p.addresses, url) {
			p.addresses = append(p.addresses, url)
		}
	}
	if len(p.out) > outputBytes {
		p.out = append(p.out[:0], p.out[len(p.out)-outputBytes:]...)
		p.cut = true
	}
	return len(b), nil
}

// output is what is kept, safe to show.
func (p *process) output() string {
	p.mu.Lock()
	raw := slices.Clone(p.out)
	cut := p.cut
	p.mu.Unlock()
	// A cut first line could hold half a credential that no pattern matches.
	if cut {
		raw = raw[bytes.IndexByte(raw, '\n')+1:]
	}
	return redact.Text(string(ansi.ReplaceAll(raw, nil)))
}

func (p *process) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *process) view() Run {
	run := p.info
	running := p.running()
	p.mu.Lock()
	run.ExitCode = p.exit
	switch {
	case running:
		run.Status, run.Addresses = "running", slices.Clone(p.addresses)
	case p.stopped:
		run.Status, run.ExitCode = "stopped", 0
	case p.exit == 0:
		run.Status = "exited"
	default:
		run.Status = "failed"
	}
	p.mu.Unlock()
	if run.Status == "failed" {
		out := p.output()
		run.Tail = strings.ToValidUTF8(out[max(0, len(out)-tailBytes):], "")
	}
	return run
}

// stop asks the whole tree to end and forces it after stopGrace.
func (p *process) stop() error {
	if !p.running() {
		return nil
	}
	p.mu.Lock()
	p.stopped = true
	p.mu.Unlock()
	// The tree also holds what moved out of the command's process group.
	subprocess.End(subprocess.Tree(p.cmd.Process.Pid), stopGrace)
	_ = p.sup.TerminateWithin(time.Second)
	select {
	case <-p.done:
		return nil
	case <-time.After(stopGrace):
		return errStillRunning
	}
}

// childEnv names what a command gets, so no secret of the app reaches it; the
// login shell adds the person's own setup.
func childEnv() []string {
	env := processenv.Base()
	processenv.PreserveHost(env,
		"HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "SSH_AUTH_SOCK",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME",
		"GOPATH", "GOROOT", "NVM_DIR", "PNPM_HOME", "BUN_INSTALL", "VOLTA_HOME", "ASDF_DIR", "JAVA_HOME",
	)
	// Plain output, and no browser window of the server's own.
	env["TERM"], env["NO_COLOR"], env["FORCE_COLOR"], env["BROWSER"] = "dumb", "1", "0", "none"
	// Python would hold a server's address back until its buffer fills.
	env["PYTHONUNBUFFERED"] = "1"
	return processenv.List(env)
}

func (s *Service) records() string { return filepath.Join(s.root, "project-script-processes") }

// StartCommand runs an approved command in the thread's folder, or returns its
// run when it is already going.
func (s *Service) StartCommand(ctx context.Context, sessionID, folder, id string) (Run, error) {
	s.swept.Wait()
	where, command, err := s.command(ctx, sessionID, folder, id)
	if err != nil {
		return Run{}, err
	}
	key := where.folder + "\x00" + id
	p, started, err := s.spawn(key, where.folder, command)
	if err != nil {
		return Run{}, err
	}
	if started {
		subprocess.Watch(s.records(), p.cmd.Process.Pid, p.done)
	}
	return p.view(), nil
}

func (s *Service) spawn(key, folder string, command Command) (*process, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.runs[key]; p != nil && p.running() {
		return p, false, nil
	}
	if !command.Approved {
		return nil, false, &ApprovalError{Folder: folder, Text: command.Text}
	}
	if s.stopping {
		return nil, false, errors.New("the app is stopping")
	}
	running := 0
	for _, p := range s.runs {
		if p.running() {
			running++
		}
	}
	if running >= maxRunning {
		return nil, false, ErrTooMany
	}
	shell, args := shellcmd.Command("", command.Command, true)
	cmd := exec.Command(shell, args...)
	cmd.Dir = folder
	cmd.Env = childEnv()
	p := &process{
		info: Run{ID: command.ID, Folder: folder, Command: command.Command, StartedAt: time.Now().UTC()},
		cmd:  cmd,
		sup:  subprocess.New(cmd),
		done: make(chan struct{}),
	}
	cmd.Stdout, cmd.Stderr = p, p
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	if err := p.sup.Started(); err != nil {
		_ = p.sup.Terminate()
		_ = cmd.Wait()
		return nil, false, err
	}
	s.runs[key] = p
	go func() {
		_ = cmd.Wait()
		// Nothing the command left in its group outlives it.
		_ = p.sup.Terminate()
		p.mu.Lock()
		p.exit = cmd.ProcessState.ExitCode()
		p.mu.Unlock()
		close(p.done)
	}()
	return p, true, nil
}

func (s *Service) find(ctx context.Context, sessionID, folder, id string) (*process, error) {
	where, err := s.locate(ctx, sessionID, folder)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.runs[where.folder+"\x00"+id]
	if p == nil {
		return nil, ErrUnknownCommand
	}
	return p, nil
}

// StopCommand ends a run and everything it started.
func (s *Service) StopCommand(ctx context.Context, sessionID, folder, id string) error {
	p, err := s.find(ctx, sessionID, folder, id)
	if err != nil {
		return err
	}
	return p.stop()
}

// Output is the end of a run's output, redacted.
func (s *Service) Output(ctx context.Context, sessionID, folder, id string) (string, error) {
	p, err := s.find(ctx, sessionID, folder, id)
	if err != nil {
		return "", err
	}
	return p.output(), nil
}

func (s *Service) runsIn(folder string) []Run {
	s.mu.Lock()
	defer s.mu.Unlock()
	runs := []Run{}
	for _, p := range s.runs {
		if p.info.Folder == folder {
			runs = append(runs, p.view())
		}
	}
	slices.SortFunc(runs, func(a, b Run) int { return strings.Compare(a.ID, b.ID) })
	return runs
}

// Start ends servers an earlier backend left running and returns at once.
func (s *Service) Start() {
	if _, err := os.Stat(s.records()); err != nil {
		return
	}
	s.swept.Add(1)
	go func() {
		defer s.swept.Done()
		subprocess.Sweep(s.records())
	}()
}

// Stop ends every running command, waiting no longer than ctx allows.
func (s *Service) Stop(ctx context.Context) error {
	s.swept.Wait()
	s.mu.Lock()
	s.stopping = true
	var all []*process
	for _, p := range s.runs {
		all = append(all, p)
	}
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range all {
		wg.Go(func() { _ = p.stop() })
	}
	stopped := make(chan struct{})
	go func() {
		wg.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
		return nil
	case <-ctx.Done():
		for _, p := range all {
			if p.running() {
				_ = p.sup.TerminateWithin(0)
			}
		}
		return ctx.Err()
	}
}
