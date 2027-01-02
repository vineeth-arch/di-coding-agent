package app

import (
	"context"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/bots"
	"github.com/gluonfield/jaz/backend/internal/safego"
	"go.uber.org/fx"
)

var botWatchInterval = 30 * time.Second

func StartBotTaskWatch(lc fx.Lifecycle, service *bots.Service, recovered <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			safego.Go(log.Default(), "bot task watch", func() {
				defer close(done)
				select {
				case <-recovered:
					service.RunWatch(ctx, botWatchInterval)
				case <-ctx.Done():
				}
			}, nil)
			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()
			awaitJob(stop, log.Default(), "bot task watch", done)
			return nil
		},
	})
}
