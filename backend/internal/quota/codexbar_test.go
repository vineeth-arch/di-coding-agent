package quota

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCLIRunnerReturnsWhenAChildKeepsThePipeOpen(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "codexbar")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\necho '{}'\nsleep 20 &\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	runner := CLIRunner{Binary: binary}
	start := time.Now()
	out, err := runner.UsageJSON(context.Background(), "codex")
	if err != nil || string(out) != "{}" {
		t.Fatalf("usage = %q, %v", out, err)
	}
	runner.Available()
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("waited %s on a child that outlived codexbar", took)
	}
}
