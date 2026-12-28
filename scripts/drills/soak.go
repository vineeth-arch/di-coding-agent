package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

type sample struct{ mb, files, processes int }

// measure reads the backend's memory and open files, and counts the live
// processes below it.
func (b *backend) measure() sample {
	pid := strconv.Itoa(b.cmd.Process.Pid)
	kb := must(strconv.Atoi(strings.TrimSpace(string(must(exec.Command("/bin/ps", "-o", "rss=", "-p", pid).Output())))))
	open, _ := exec.Command("/usr/sbin/lsof", "-n", "-P", "-p", pid).Output()
	parents := map[string][]string{}
	for line := range strings.Lines(string(must(exec.Command("/bin/ps", "-axo", "pid=,ppid=").Output()))) {
		if f := strings.Fields(line); len(f) == 2 {
			parents[f[1]] = append(parents[f[1]], f[0])
		}
	}
	below := parents[pid]
	for i := 0; i < len(below); i++ {
		below = append(below, parents[below[i]]...)
	}
	return sample{kb / 1024, strings.Count(string(open), "\n"), len(below)}
}

func median(samples []sample, of func(sample) int) int {
	values := make([]int, len(samples))
	for i, s := range samples {
		values[i] = of(s)
	}
	slices.Sort(values)
	return values[len(values)/2]
}

func soakLength() (time.Duration, time.Duration) {
	length := must(time.ParseDuration(os.Getenv("SOAK")))
	return length, max(length/1440, time.Second)
}

// send adds one message to a thread, or starts a thread with it.
func (e *env) send(b *backend, thread, text string) string {
	if thread != "" {
		b.api("POST", "/v1/threads/"+thread+"/turns", map[string]any{"text": text, "client_request_id": text, "mode": "queue"})
		return thread
	}
	var created struct {
		ID string `json:"id"`
	}
	must(0, json.Unmarshal(b.api("POST", "/v1/threads", map[string]any{
		"agent": "drill", "directory": e.path("work"), "title": "soak",
		"initial_message": map[string]any{"text": text}, "client_message_id": text,
	}), &created))
	return created.ID
}

// soakSteady keeps one backend up with a turn every tick and a routine every
// minute. The last quarter must not use more than the second one.
func soakSteady(e *env) string {
	length, tick := soakLength()
	e.configure("soak")
	b := e.up()
	b.api("POST", "/v1/loops", map[string]any{
		"name": "soak", "prompt": "SOAK-ROUTINE", "acp_agent": "drill", "directory": e.path("work"),
		"schedule": map[string]any{"kind": "cron", "expr": "* * * * *", "timezone": "UTC"},
	})
	log := must(os.Create(os.Getenv("SOAK_LOG")))
	defer log.Close()
	var samples []sample
	thread, sent := "", 0
	for start := time.Now(); time.Since(start) < length; time.Sleep(tick) {
		if sent%50 == 0 {
			thread = ""
		}
		sent++
		thread = e.send(b, thread, fmt.Sprintf("SOAK-%06d", sent))
		if b.exited(0) {
			fail("the backend stopped: %s", b.lastError())
		}
		s := b.measure()
		samples = append(samples, s)
		fmt.Fprintf(log, "%s,%d,%d,%d,%d\n", time.Now().Format(time.RFC3339), sent, s.mb, s.files, s.processes)
	}
	e.wait("the last turn", time.Minute, func() bool { return e.prompts(fmt.Sprintf("SOAK-%06d", sent)) > 0 })
	got, routines := e.prompts("SOAK-0"), e.prompts("SOAK-ROUTINE")
	quarter := len(samples) / 4
	early, late := samples[quarter:2*quarter], samples[3*quarter:]
	grew := func(of func(sample) int, slack int) (string, bool) {
		before, after := median(early, of), median(late, of)
		return fmt.Sprintf("%d->%d", before, after), after <= before+before/5+slack
	}
	mb, mbOK := grew(func(s sample) int { return s.mb }, 20)
	files, filesOK := grew(func(s sample) int { return s.files }, 10)
	processes, processesOK := grew(func(s sample) int { return s.processes }, 2)
	return report(fmt.Sprintf("turns=%d/%d routine_runs=%d/%d memory_mb=%s open_files=%s processes=%s", got, sent, routines, int(length.Minutes()), mb, files, processes),
		got == sent && routines >= int(length.Minutes())-2 && mbOK && filesOK && processesOK)
}

// soakCrashes kills or stops the backend in the middle of a turn, over and
// over. Every message must be in the history once, and nothing left running.
func soakCrashes(e *env) string {
	length, tick := soakLength()
	e.configure("soak")
	b := e.up()
	threads := map[string]string{}
	crashes, slowest := 0, time.Duration(0)
	for start := time.Now(); time.Since(start) < length; time.Sleep(10 * tick) {
		crashes++
		text := fmt.Sprintf("SOAK-SLOW-%06d", crashes)
		threads[text] = e.send(b, "", text)
		e.wait("the agent to receive "+text, 20*time.Second, func() bool { return e.prompts(text) > 0 })
		time.Sleep(500 * time.Millisecond)
		if crashes%2 == 0 {
			if _, ok := b.stop(30 * time.Second); !ok || !clean(b) {
				fail("stop %d was not clean", crashes)
			}
		} else {
			b.cmd.Process.Kill()
			<-b.done
		}
		b = e.start(b.data, b.addr)
		slowest = max(slowest, b.healthy(20*time.Second))
	}
	time.Sleep(5 * time.Second)
	wrong := 0
	for text, thread := range threads {
		if userMessages(b, thread, text) != 1 {
			wrong++
		}
	}
	b.stop(30 * time.Second)
	time.Sleep(500 * time.Millisecond)
	left := len(e.alive("agent"))
	return report(fmt.Sprintf("restarts=%d slowest_start=%.2fs lost_or_repeated=%d left_running=%d", crashes, slowest.Seconds(), wrong, left), wrong == 0 && left == 0)
}
