package execpath

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func Resolve(executable string) (string, error) {
	executable = strings.TrimSpace(executable)
	if executable == "" {
		return "", fmt.Errorf("command is not configured")
	}
	if filepath.IsAbs(executable) {
		info, err := os.Stat(executable)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", fmt.Errorf("%s is a directory", executable)
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			return "", fmt.Errorf("%s is not executable", executable)
		}
		return executable, nil
	}
	if path, err := exec.LookPath(executable); err == nil {
		return path, nil
	}
	return loginShellExecutable(executable)
}

func ResolveInDirs(dirs, executable string) (string, error) {
	for _, dir := range filepath.SplitList(strings.TrimSpace(dirs)) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, name := range []string{executable, executable + ".exe"} {
			if resolved, err := Resolve(filepath.Join(dir, name)); err == nil {
				return resolved, nil
			}
		}
	}
	return Resolve(executable)
}

func ResolveInPath(executable, pathList string) (string, error) {
	executable = strings.TrimSpace(executable)
	if executable == "" || filepath.IsAbs(executable) {
		return Resolve(executable)
	}
	for _, dir := range filepath.SplitList(pathList) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, name := range []string{executable, executable + ".exe"} {
			if resolved, err := Resolve(filepath.Join(dir, name)); err == nil {
				return resolved, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func loginShellExecutable(executable string) (string, error) {
	if runtime.GOOS == "windows" {
		return "", exec.ErrNotFound
	}
	if strings.ContainsAny(executable, `/\`+"\x00") {
		return "", exec.ErrNotFound
	}
	shell := os.Getenv("SHELL")
	if strings.TrimSpace(shell) == "" {
		shell = "/bin/zsh"
	}
	out, err := runLoginShell(shell, executable)
	if err != nil && shell != "/bin/sh" {
		out, err = runLoginShell("/bin/sh", executable)
	}
	path := strings.TrimSpace(string(out))
	if err != nil || path == "" {
		return "", exec.ErrNotFound
	}
	return strings.Split(path, "\n")[0], nil
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if !strings.ContainsAny(value, " \t\n\"'\\$`!|&;()<>*?[]{}") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// loginShellTimeout bounds each login-shell lookup: it runs during server
// startup, and a slow or interactive shell profile must not block it.
var loginShellTimeout = 3 * time.Second

func runLoginShell(shell, executable string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), loginShellTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-lc", "command -v "+shellQuote(executable))
	cmd.WaitDelay = 500 * time.Millisecond // a profile's background children may hold stdout open
	return cmd.Output()
}
