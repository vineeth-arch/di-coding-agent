//go:build !windows

package subprocess

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// processes lists the live processes, or none when ps cannot say.
func processes() []Process {
	// ucomm is the executable the kernel ran; a process cannot retitle it.
	cmd := exec.Command("/bin/ps", "-axo", "pid=,ppid=,pgid=,stat=,lstart=,ucomm=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	raw, err := cmd.Output()
	if err != nil {
		return nil
	}
	var out []Process
	for line := range strings.Lines(string(raw)) {
		f := strings.Fields(line)
		if len(f) < 10 || strings.HasPrefix(f[3], "Z") {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		pgid, _ := strconv.Atoi(f[2])
		started, err := time.ParseInLocation(time.ANSIC, strings.Join(f[4:9], " "), time.Local)
		if err != nil {
			continue
		}
		out = append(out, Process{PID: pid, PPID: ppid, PGID: pgid, Started: started, Exe: strings.Join(f[9:], " ")})
	}
	return out
}

func exists(pid int) bool { return syscall.Kill(pid, 0) != syscall.ESRCH }

func signal(pid int, force bool) {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(pid, sig)
}
