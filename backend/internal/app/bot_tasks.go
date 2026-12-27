package app

import (
	"context"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/bots"
	"go.uber.org/fx"
)

func StartBotTaskWatch(lc fx.Lifecycle, service *bots.Service, recovered <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				select {
				case <-recovered:
					service.RunWatch(ctx, 30*time.Second)
				case <-ctx.Done():
				}
			}()
			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()
			awaitJob(stop, log.Default(), "bot task watch", done)
			return nil
		},
	})
}
