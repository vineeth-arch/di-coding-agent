package app

import (
	"context"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/safego"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/sessionrecovery"
	"go.uber.org/fx"
)

// jobStopLimit is how long shutdown waits for a background job. fx skips every
// later stop hook once its own context ends, so a job is given up on early.
const jobStopLimit = 2 * time.Second

func awaitJob(ctx context.Context, logger *log.Logger, step string, done <-chan struct{}) {
	ctx, cancel := context.WithTimeout(ctx, jobStopLimit)
	defer cancel()
	acp.Await(ctx, logger, step, done)
}

func StartSessionRecovery(lc fx.Lifecycle, store sessionrecovery.Store, runtime sessionrecovery.Runtime, locks *sessionlock.Locks, events *sessionevents.Bus, logger *log.Logger, resumeQueue func(context.Context) error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			safego.Go(logger, "chat recovery", func() {
				defer close(done)
				if err := sessionrecovery.Resume(ctx, store, runtime, locks, events, logger); err != nil && ctx.Err() == nil {
					logger.Error("chat restart recovery failed", "error", err)
				}
				if ctx.Err() == nil {
					if err := resumeQueue(ctx); err != nil {
						logger.Error("queued turn restart recovery failed", "error", err)
					}
				}
			}, nil)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			cancel()
			awaitJob(ctx, logger, "chat recovery", done)
			// A clean stop proves no resume took the process down.
			if err := sessionrecovery.ForgetAll(store); err != nil {
				logger.Error("clear chat resume counts", "error", err)
			}
			return nil
		},
	})
}
