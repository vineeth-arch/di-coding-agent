// Package safego keeps a panic in one background job from ending the process.
package safego

import (
	"fmt"
	"runtime/debug"

	"github.com/charmbracelet/log"
)

// Go runs fn in a goroutine. A panic is logged with its stack and handed to
// onPanic, which may be nil. Do not use it for storage code: after a panic
// there the process must restart.
func Go(logger *log.Logger, name string, fn func(), onPanic func(error)) {
	go Run(logger, name, fn, onPanic)
}

// Run is Go on the calling goroutine.
func Run(logger *log.Logger, name string, fn func(), onPanic func(error)) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Errorf("%s: panic: %v", name, r)
			logger.Error("background job panicked", "job", name, "error", err, "stack", string(debug.Stack()))
			if onPanic != nil {
				onPanic(err)
			}
		}
	}()
	fn()
}
