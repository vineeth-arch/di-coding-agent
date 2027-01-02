package safego

import (
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/log"
)

func TestPanicReachesHandlerInsteadOfEndingTheProcess(t *testing.T) {
	failed := make(chan error, 1)
	Go(log.New(io.Discard), "sync", func() { panic("boom") }, func(err error) { failed <- err })
	if err := <-failed; !strings.Contains(err.Error(), "sync: panic: boom") {
		t.Fatal(err)
	}
}
