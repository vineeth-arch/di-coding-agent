// Failure drills against the real backend binary, and the fake ACP agent they use.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	first    = "DRILL-ONE"
	second   = "DRILL-TWO"
	recovery = "Continue from where you left off."
)

// failures are what real agents say, by the mode that makes ours say it.
var failures = map[string]string{
	"offline": "API Error: Connection closed mid-response. The response above may be incomplete.",
	"limited": "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 0m1s.",
}

func main() {
	if len(os.Args) == 4 && os.Args[1] == "agent" {
		agent(os.Args[2], os.Args[3])
		return
	}
	tmp, names := os.Args[1], os.Args[2:]
	drills := []struct {
		name string
		run  func(*env) string
	}{
		{"sigterm-at-healthy", sigtermAtHealthy},
		{"shutdown-idle", shutdownIdle},
		{"shutdown-busy", func(e *env) string { return shutdownBusy(e, "child") }},
		{"shutdown-busy-detached", func(e *env) string { return shutdownBusy(e, "detached") }},
		{"kill9-midturn", kill9},
		{"reopen-fast", func(e *env) string { return reopen(e, "hang") }},
		{"reopen-slow-quit", func(e *env) string { return reopen(e, "detached") }},
		{"quit-with-queue", func(e *env) string { return quitWithQueue(e, "hang") }},
		{"quit-with-queue-slow", func(e *env) string { return quitWithQueue(e, "detached") }},
		{"crash-loop", func(e *env) string { return crashLoop(e, "crash") }},
		{"crash-loop-after-output", func(e *env) string { return crashLoop(e, "crash-late") }},
		{"newer-db", newerDB},
		{"migration-backup", migrationBackup},
		{"port-taken", portTaken},
		{"shutdown-draining", shutdownDraining},
		{"shutdown-starting", shutdownStarting},
		{"network-retry", func(e *env) string {
			return continuesOnce(e, "offline", "The connection to the provider failed.", 30*time.Second)
		}},
		{"limit-reset", func(e *env) string {
			return continuesOnce(e, "limited", "The usage limit that stopped you has reset.", 100*time.Second)
		}},
		{"soak-steady", soakSteady},
		{"soak-crashes", soakCrashes},
	}
	for _, name := range names {
		known := false
		for _, d := range drills {
			known = known || d.name == name
		}
		if !known {
			fmt.Println("unknown drill:", name)
			os.Exit(2)
		}
	}
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		envs   []*env
		failed bool
	)
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-interrupted
		mu.Lock()
		for _, e := range envs {
			e.cleanup()
		}
		os.Exit(130)
	}()
	for _, d := range drills {
		if len(names) > 0 && !slices.Contains(names, d.name) || len(names) == 0 && strings.HasPrefix(d.name, "soak-") {
			continue
		}
		e := &env{name: d.name, dir: filepath.Join(tmp, d.name), bin: filepath.Join(tmp, "jaz")}
		mu.Lock()
		envs = append(envs, e)
		mu.Unlock()
		wg.Go(func() {
			status, detail := "PASS", ""
			func() {
				defer e.cleanup()
				defer func() {
					switch r := recover().(type) {
					case nil:
					case skip:
						status, detail = "SKIP", string(r)
					default:
						status, detail = "FAIL", fmt.Sprint(r)
					}
				}()
				e.setup()
				detail = d.run(e)
			}()
			mu.Lock()
			defer mu.Unlock()
			failed = failed || status == "FAIL"
			fmt.Println(status, d.name, detail)
		})
	}
	wg.Wait()
	if failed {
		os.RemoveAll(tmp)
		os.Exit(1)
	}
}

type skip string

func fail(format string, args ...any) { panic(fmt.Sprintf(format, args...)) }

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// env is one drill's private data folder, home and processes.
type env struct {
	name, dir, bin string
	mu             sync.Mutex
	backends       []*backend
}

func (e *env) path(p ...string) string { return filepath.Join(append([]string{e.dir}, p...)...) }

func (e *env) setup() {
	for _, d := range []string{"data", "home", "work", "tmp"} {
		must(0, os.MkdirAll(e.path(d), 0o700))
	}
}

func (e *env) cleanup() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, b := range e.backends {
		b.cmd.Process.Kill()
		<-b.done
	}
	for _, kind := range []string{"agent", "child"} {
		for _, pid := range e.alive(kind) {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// configure declares the fake agent; mode picks what it does with a turn.
func (e *env) configure(mode string) {
	self := must(os.Executable())
	config := map[string]any{"jaz": map[string]any{"acp": map[string]any{"agents": map[string]any{
		"drill": map[string]any{"command": self, "args": []string{"agent", e.dir, mode}},
	}}}}
	must(0, os.WriteFile(e.path("config.yaml"), must(json.Marshal(config)), 0o600))
}

type backend struct {
	cmd            *exec.Cmd
	addr, data     string
	stdout, stderr *buffer
	done           chan struct{}
	started        time.Time
}

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func freeAddr() string {
	for {
		l := must(net.Listen("tcp", "127.0.0.1:0"))
		addr := l.Addr().String()
		l.Close()
		if !strings.HasSuffix(addr, ":5399") {
			return addr
		}
	}
}

// start runs the real backend. Its environment is built from nothing, so no
// provider key, real agent CLI or .env file reaches it, and outbound HTTP goes
// to a dead proxy.
func (e *env) start(data, addr string) *backend {
	if _, err := os.Stat(e.path("config.yaml")); err != nil {
		e.configure("hang")
	}
	b := &backend{cmd: exec.Command(e.bin), addr: addr, data: data, stdout: &buffer{}, stderr: &buffer{}, done: make(chan struct{}), started: time.Now()}
	b.cmd.Dir = e.dir
	b.cmd.Env = []string{
		"DICODING_HOME=" + data, "DICODING_ADDR=" + addr, "HOME=" + e.path("home"), "TMPDIR=" + e.path("tmp"),
		"APPLICATION_CONFIG=" + e.path("config.yaml"), "PATH=/usr/bin:/bin", "GOTRACEBACK=all",
		"HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9",
	}
	b.cmd.Stdout, b.cmd.Stderr = b.stdout, b.stderr
	// Agents share the backend's stderr; do not let a survivor hold Wait open.
	b.cmd.WaitDelay = 200 * time.Millisecond
	must(0, b.cmd.Start())
	e.mu.Lock()
	e.backends = append(e.backends, b)
	e.mu.Unlock()
	go func() { b.cmd.Wait(); close(b.done) }()
	return b
}

func (b *backend) exited(within time.Duration) bool {
	// An exit that has happened wins over a zero wait, which select would not say.
	select {
	case <-b.done:
		return true
	default:
	}
	select {
	case <-b.done:
		return true
	case <-time.After(within):
		return false
	}
}

func (b *backend) lastError() string {
	lines := strings.Split(strings.TrimSpace(b.stderr.String()), "\n")
	return lines[len(lines)-1]
}

func (b *backend) healthy(within time.Duration) time.Duration {
	for time.Since(b.started) < within {
		if b.exited(0) {
			fail("backend exited before healthy: %s", b.lastError())
		}
		client := http.Client{Timeout: time.Second}
		if res, err := client.Get("http://" + b.addr + "/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return time.Since(b.started)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	fail("not healthy within %s", within)
	return 0
}

func (e *env) up() *backend {
	b := e.start(e.path("data"), freeAddr())
	b.healthy(20 * time.Second)
	return b
}

func (b *backend) api(method, path string, body any) []byte {
	var auth struct {
		Key string `json:"api_key"`
	}
	must(0, json.Unmarshal(must(os.ReadFile(filepath.Join(b.data, "auth.json"))), &auth))
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(must(json.Marshal(body)))
	}
	req := must(http.NewRequest(method, "http://"+b.addr+path, reader))
	req.Header.Set("Authorization", "Bearer "+auth.Key)
	client := http.Client{Timeout: 20 * time.Second}
	res := must(client.Do(req))
	defer res.Body.Close()
	out := must(io.ReadAll(res.Body))
	if res.StatusCode >= 300 {
		fail("%s %s: %s %s", method, path, res.Status, out)
	}
	return out
}

// turn starts a thread whose first turn the fake agent holds open.
func (e *env) turn(b *backend) string {
	var thread struct {
		ID string `json:"id"`
	}
	must(0, json.Unmarshal(b.api("POST", "/v1/threads", map[string]any{
		"agent": "drill", "directory": e.path("work"), "title": "drill",
		"initial_message": map[string]any{"text": first}, "client_message_id": "drill-one",
	}), &thread))
	e.wait("the agent to receive the turn", 15*time.Second, func() bool { return e.prompts(first) > 0 })
	e.wait("the backend to record the agent's output", 10*time.Second, func() bool {
		return bytes.Contains(b.api("GET", "/v1/threads/"+thread.ID+"/messages", nil), []byte("working"))
	})
	return thread.ID
}

func (e *env) wait(what string, within time.Duration, ok func() bool) {
	for deadline := time.Now().Add(within); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			fail("timed out waiting for %s", what)
		}
	}
}

// records reads what the fake agents wrote: "kind value" lines.
func (e *env) records(kind string) []string {
	raw, _ := os.ReadFile(e.path("agent.log"))
	var out []string
	for line := range strings.Lines(string(raw)) {
		if k, v, _ := strings.Cut(strings.TrimSpace(line), " "); k == kind {
			out = append(out, v)
		}
	}
	return out
}

func (e *env) pids(kind string) []int {
	var out []int
	for _, v := range e.records(kind) {
		out = append(out, must(strconv.Atoi(v)))
	}
	return out
}

func (e *env) prompts(marker string) int {
	n := 0
	for _, p := range e.records("prompt") {
		if strings.Contains(p, marker) {
			n++
		}
	}
	return n
}

// alive lists the processes of a kind that still run. macOS reuses process
// ids, so an id counts only while its command line is the one started here.
func (e *env) alive(kind string) (out []int) {
	command := map[string]string{"agent": " agent " + e.dir + " ", "child": "/bin/sleep 120"}[kind]
	running := map[int]bool{}
	listed, _ := exec.Command("/bin/ps", "-axwwo", "pid=,command=").Output()
	for line := range strings.Lines(string(listed)) {
		line = strings.TrimSpace(line)
		id, rest, _ := strings.Cut(line, " ")
		if pid, err := strconv.Atoi(id); err == nil && strings.Contains(rest+" ", command) {
			running[pid] = true
		}
	}
	for _, pid := range e.pids(kind) {
		if running[pid] {
			out = append(out, pid)
		}
	}
	return out
}

// stop sends SIGTERM and returns how long the exit took.
func (b *backend) stop(limit time.Duration) (time.Duration, bool) {
	start := time.Now()
	b.cmd.Process.Signal(syscall.SIGTERM)
	ok := b.exited(limit)
	return time.Since(start), ok
}

// dump repeats a slow shutdown and takes a goroutine dump at the 5 s mark.
func (e *env) dump(prepare func(*env) *backend) string {
	again := &env{name: e.name, dir: e.dir + "-dump", bin: e.bin}
	defer again.cleanup()
	again.setup()
	b := prepare(again)
	if _, ok := b.stop(5 * time.Second); ok {
		return "second run exited within 5s, no dump"
	}
	b.cmd.Process.Signal(syscall.SIGQUIT)
	b.exited(5 * time.Second)
	dir := filepath.Join(os.TempDir(), "drill-dumps")
	must(0, os.MkdirAll(dir, 0o700))
	file := filepath.Join(dir, e.name+".txt")
	must(0, os.WriteFile(file, []byte(b.stderr.String()), 0o600))
	return "goroutine dump: " + file
}

func shutdown(e *env, limit time.Duration, prepare func(*env) *backend) (string, bool) {
	b := prepare(e)
	took, ok := b.stop(30 * time.Second)
	detail := fmt.Sprintf("exit=%.2fs limit=%s", took.Seconds(), limit)
	if !ok {
		detail = fmt.Sprintf("still running after 30s, limit=%s", limit)
	}
	detail += fmt.Sprintf(" state=%q", b.cmd.ProcessState)
	time.Sleep(300 * time.Millisecond)
	agents, children := e.alive("agent"), e.alive("child")
	if len(e.pids("agent")) > 0 {
		detail += fmt.Sprintf(" agents_alive=%d/%d grandchildren_alive=%d/%d", len(agents), len(e.pids("agent")), len(children), len(e.pids("child")))
	}
	if took > 5*time.Second {
		detail += " " + e.dump(prepare)
	}
	return detail, ok && took <= limit && clean(b) && len(agents)+len(children) == 0
}

func report(detail string, ok bool) string {
	if !ok {
		fail("%s", detail)
	}
	return detail
}

// clean reports whether the backend ran its own shutdown and exited 0.
func clean(b *backend) bool { return b.cmd.ProcessState != nil && b.cmd.ProcessState.ExitCode() == 0 }

// sigtermAtHealthy stops the backend the moment it first reports healthy.
func sigtermAtHealthy(e *env) string {
	b := e.start(e.path("data"), freeAddr())
	b.healthy(20 * time.Second)
	took, ok := b.stop(30 * time.Second)
	return report(fmt.Sprintf("exit=%.2fs limit=5s state=%q", took.Seconds(), b.cmd.ProcessState), ok && took <= 5*time.Second && clean(b))
}

func shutdownIdle(e *env) string {
	return report(shutdown(e, 5*time.Second, (*env).up))
}

// continuesOnce starts an ordinary chat whose agent fails with the error of
// mode, and wants the backend to continue it by itself, exactly once.
func continuesOnce(e *env, mode, prompt string, within time.Duration) string {
	e.configure(mode)
	b := e.up()
	b.api("POST", "/v1/threads", map[string]any{
		"agent": "drill", "directory": e.path("work"), "title": "drill",
		"initial_message": map[string]any{"text": first}, "client_message_id": "drill-one",
	})
	started := time.Now()
	e.wait("the chat to continue by itself", within, func() bool { return e.prompts(prompt) > 0 })
	took := time.Since(started)
	time.Sleep(6 * time.Second)
	n := e.prompts(prompt)
	return report(fmt.Sprintf("continued after %.0fs, %d time(s)", took.Seconds(), n), n == 1 && e.prompts(first) == 1)
}

func shutdownBusy(e *env, mode string) string {
	return report(shutdown(e, 15*time.Second, func(e *env) *backend {
		e.configure(mode)
		b := e.up()
		e.turn(b)
		e.wait("the grandchild", 5*time.Second, func() bool { return len(e.pids("child")) > 0 })
		return b
	}))
}

// shutdownDraining holds shutdown open with an agent that ignores SIGTERM, and
// wants /health to say the backend is going away.
func shutdownDraining(e *env) string {
	e.configure("stubborn")
	b := e.up()
	e.turn(b)
	b.cmd.Process.Signal(syscall.SIGTERM)
	draining := false
	client := http.Client{Timeout: time.Second}
	for !draining && !b.exited(0) {
		if res, err := client.Get("http://" + b.addr + "/health"); err == nil {
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			draining = bytes.Contains(body, []byte(`"draining":true`))
		}
		time.Sleep(50 * time.Millisecond)
	}
	exited := b.exited(30 * time.Second)
	return report(fmt.Sprintf("draining=%t state=%q", draining, b.cmd.ProcessState), draining && exited && clean(b))
}

// shutdownStarting stops the backend while an agent has not answered initialize.
func shutdownStarting(e *env) string {
	return report(shutdown(e, 5*time.Second, func(e *env) *backend {
		e.configure("mute")
		b := e.up()
		b.api("POST", "/v1/threads", map[string]any{
			"agent": "drill", "directory": e.path("work"), "title": "drill",
			"initial_message": map[string]any{"text": first}, "client_message_id": "drill-one",
		})
		e.wait("the agent to start", 15*time.Second, func() bool { return len(e.pids("agent")) > 0 })
		return b
	}))
}

// userMessages counts the user messages in a thread's history carrying marker.
func userMessages(b *backend, id, marker string) int {
	var walk func(any) int
	walk = func(v any) int {
		n := 0
		switch v := v.(type) {
		case []any:
			for _, item := range v {
				n += walk(item)
			}
		case map[string]any:
			if v["role"] == "user" {
				if bytes.Contains(must(json.Marshal(v)), []byte(marker)) {
					return 1
				}
				return 0
			}
			for _, item := range v {
				n += walk(item)
			}
		}
		return n
	}
	var history any
	must(0, json.Unmarshal(b.api("GET", "/v1/threads/"+id+"/messages", nil), &history))
	return walk(history)
}

func kill9(e *env) string {
	e.configure("child")
	b := e.up()
	id := e.turn(b)
	e.wait("the grandchild", 5*time.Second, func() bool { return len(e.pids("child")) > 0 })
	old := e.pids("agent")
	oldChildren := e.pids("child")
	b.cmd.Process.Kill()
	<-b.done
	next := e.start(b.data, b.addr)
	took := next.healthy(10 * time.Second)
	// The turn is resumed after the leftovers are dealt with.
	e.wait("the resumed turn", 20*time.Second, func() bool { return e.prompts(recovery) > 0 })
	messages := userMessages(next, id, first)
	agents, children := 0, 0
	for _, pid := range e.alive("agent") {
		if slices.Contains(old, pid) {
			agents++
		}
	}
	for _, pid := range e.alive("child") {
		if slices.Contains(oldChildren, pid) {
			children++
		}
	}
	return report(fmt.Sprintf("healthy=%.2fs user_messages=%d old_agents_alive=%d/%d old_grandchildren_alive=%d recovery_prompts=%d",
		took.Seconds(), messages, agents, len(old), children, e.prompts(recovery)), messages == 1 && agents == 0 && children == 0)
}

func reopen(e *env, mode string) string {
	e.configure(mode)
	a := e.up()
	e.turn(a)
	a.cmd.Process.Signal(syscall.SIGTERM)
	b := e.start(a.data, freeAddr())
	took := b.healthy(15 * time.Second)
	overlap := !a.exited(0)
	if !a.exited(20 * time.Second) {
		fail("first backend did not exit")
	}
	if !clean(a) {
		fail("first backend did not shut down cleanly: %s", a.cmd.ProcessState)
	}
	time.Sleep(time.Second)
	if b.exited(0) {
		fail("second backend died: %s", b.lastError())
	}
	return fmt.Sprintf("second_healthy=%.2fs first_still_running_then=%t", took.Seconds(), overlap)
}

func quitWithQueue(e *env, mode string) string {
	e.configure(mode)
	b := e.up()
	id := e.turn(b)
	b.api("POST", "/v1/threads/"+id+"/turns", map[string]any{"text": second, "client_request_id": "drill-two", "mode": "queue"})
	queued := func(b *backend) int {
		return strings.Count(string(b.api("GET", "/v1/threads/"+id+"/queue", nil)), `"`+second+`"`)
	}
	if queued(b) == 0 || e.prompts(second) != 0 {
		fail("second message was not queued: queue=%d ran=%d", queued(b), e.prompts(second))
	}
	took, ok := b.stop(30 * time.Second)
	if !ok {
		fail("did not exit within 30s")
	}
	if !clean(b) {
		fail("did not shut down cleanly: %s", b.cmd.ProcessState)
	}
	during := e.prompts(second)
	closed := strings.Count(b.stderr.String(), "database is closed")
	next := e.up()
	for deadline := time.Now().Add(10 * time.Second); e.prompts(second) == 0 && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(2 * time.Second)
	ran, waiting, messages := e.prompts(second), queued(next), userMessages(next, id, second)
	survived := waiting >= 1 && ran == 0 && messages == 0 || waiting == 0 && ran == 1 && messages == 1
	return report(fmt.Sprintf("exit=%.2fs sent_to_agent=%d (during_shutdown=%d) in_queue=%d in_history=%d db_closed_errors=%d",
		took.Seconds(), ran, during, waiting, messages, closed), survived)
}

func crashLoop(e *env, mode string) string {
	e.configure(mode)
	b := e.up()
	e.turn(b)
	b.cmd.Process.Kill()
	<-b.done
	var sent []string
	for restart := 1; restart <= 4; restart++ {
		before := e.prompts(recovery)
		next := e.start(b.data, b.addr)
		crashed := next.exited(8 * time.Second)
		resumed := e.prompts(recovery) - before
		sent = append(sent, strconv.Itoa(resumed))
		if restart < 4 && (resumed == 0 || !crashed) {
			if restart == 1 {
				fail("first restart did not resume and crash: resumed=%d crashed=%t %s", resumed, crashed, next.lastError())
			}
			return fmt.Sprintf("gave up at restart %d, recovery_prompts=%s", restart, strings.Join(sent, ","))
		}
		if restart == 4 {
			return report(fmt.Sprintf("recovery_prompts_per_restart=%s fourth_crashed=%t", strings.Join(sent, ","), crashed), resumed == 0 && !crashed)
		}
	}
	return ""
}

func sqlite(db, query string) string {
	out, err := exec.Command("/usr/bin/sqlite3", db, query).CombinedOutput()
	if err != nil {
		fail("sqlite3: %s", out)
	}
	return strings.TrimSpace(string(out))
}

// freshData boots once, stops, and returns a copy of the data folder.
func (e *env) freshData() string {
	b := e.up()
	if _, ok := b.stop(30 * time.Second); !ok || !clean(b) {
		fail("fresh backend did not stop cleanly: %s", b.cmd.ProcessState)
	}
	must(0, os.CopyFS(e.path("copy"), os.DirFS(b.data)))
	return e.path("copy")
}

func newerDB(e *env) string {
	data := e.freshData()
	sqlite(filepath.Join(data, "jaz.sqlite"), "INSERT INTO goose_db_version(version_id,is_applied) VALUES(999999,1)")
	b := e.start(data, freeAddr())
	if !b.exited(20 * time.Second) {
		fail("started on a database from a newer version (still serving after 20s)")
	}
	code, message := b.cmd.ProcessState.ExitCode(), b.lastError()
	return report(fmt.Sprintf("exit=%d message=%q", code, message), code != 0 && strings.Contains(strings.ToLower(message), "newer"))
}

func migrationBackup(e *env) string {
	data := e.freshData()
	db := filepath.Join(data, "jaz.sqlite")
	const newest = "SELECT max(version_id) FROM goose_db_version"
	if v := sqlite(db, newest); v != "131" {
		fail("newest migration is %s; teach this drill to undo it", v)
	}
	sqlite(db, "ALTER TABLE threads DROP COLUMN snoozed_until_ms; DELETE FROM goose_db_version WHERE version_id=131;")
	files := func() map[string]bool {
		out := map[string]bool{}
		fs.WalkDir(os.DirFS(data), ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				out[p] = true
			}
			return nil
		})
		return out
	}
	before := files()
	b := e.start(data, freeAddr())
	b.healthy(20 * time.Second)
	if v := sqlite(db, newest); v != "131" {
		fail("migration did not run, version %s", v)
	}
	var backups []string
	for p := range files() {
		full := filepath.Join(data, p)
		head := make([]byte, 15)
		if f, err := os.Open(full); err == nil {
			io.ReadFull(f, head)
			f.Close()
		}
		if !before[p] && string(head) == "SQLite format 3" && sqlite(full, "PRAGMA quick_check") == "ok" {
			backups = append(backups, p)
		}
	}
	return report(fmt.Sprintf("migration 131 ran, backups=%d %s", len(backups), strings.Join(backups, ",")), len(backups) > 0)
}

func portTaken(e *env) string {
	l := must(net.Listen("tcp", "127.0.0.1:0"))
	defer l.Close()
	start := time.Now()
	b := e.start(e.path("data"), l.Addr().String())
	if !b.exited(20 * time.Second) {
		fail("still running after 20s")
	}
	// Only stderr counts: stdout announces the address before the bind is tried.
	code, message := b.cmd.ProcessState.ExitCode(), b.lastError()
	return report(fmt.Sprintf("exit=%d after=%.2fs message=%q want_address=%s", code, time.Since(start).Seconds(), message, b.addr),
		code != 0 && strings.Contains(message, b.addr))
}

// agent speaks just enough ACP over stdio. A turn on the first message stays
// open; mode decides what else happens.
func agent(dir, mode string) {
	log := must(os.OpenFile(filepath.Join(dir, "agent.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600))
	record := func(kind string, value any) { fmt.Fprintf(log, "%s %v\n", kind, value) }
	record("agent", os.Getpid())
	out := json.NewEncoder(os.Stdout)
	reply := func(id json.RawMessage, result any) {
		out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	var open json.RawMessage
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<25)
	for in.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				SessionID string `json:"sessionId"`
				Prompt    []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			if mode == "mute" {
				continue
			}
			if mode == "stubborn" {
				signal.Ignore(syscall.SIGTERM)
			}
			reply(msg.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true}})
		case "session/new":
			reply(msg.ID, map[string]any{"sessionId": fmt.Sprintf("drill-%d", os.Getpid())})
		case "session/prompt":
			say := func(text string) {
				out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": msg.Params.SessionID,
					"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}},
				}})
			}
			var text strings.Builder
			for _, block := range msg.Params.Prompt {
				text.WriteString(block.Text)
			}
			record("prompt", strconv.Quote(text.String()))
			switch {
			case strings.HasPrefix(mode, "crash") && strings.Contains(text.String(), recovery):
				if mode == "crash-late" {
					say("working again")
					time.Sleep(time.Second)
				}
				// The parent is the drill's own backend.
				syscall.Kill(os.Getppid(), syscall.SIGKILL)
				return
			case mode == "soak" && !strings.Contains(text.String(), recovery):
				say("working")
				if strings.Contains(text.String(), "SOAK-SLOW") {
					open = msg.ID
				} else {
					reply(msg.ID, map[string]any{"stopReason": "end_turn"})
				}
			case failures[mode] != "" && strings.Contains(text.String(), first):
				out.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32603, "message": failures[mode]}})
			case strings.Contains(text.String(), first):
				open = msg.ID
				// Output confirms the prompt, so a restart may resume the turn.
				say("working")
				if mode == "child" || mode == "detached" {
					child := exec.Command("/bin/sleep", "120")
					child.Stderr = os.Stderr
					child.SysProcAttr = &syscall.SysProcAttr{Setpgid: mode == "detached"}
					must(0, child.Start())
					record("child", child.Process.Pid)
				}
			default:
				reply(msg.ID, map[string]any{"stopReason": "end_turn"})
			}
		case "session/cancel":
			if open != nil {
				reply(open, map[string]any{"stopReason": "cancelled"})
				open = nil
			}
		case "":
		default:
			if msg.ID != nil {
				reply(msg.ID, map[string]any{})
			}
		}
	}
	if mode == "stubborn" {
		time.Sleep(time.Minute)
	}
}
