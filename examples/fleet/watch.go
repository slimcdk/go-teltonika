package fleet

import (
	"context"
	"log/slog"
	"time"
)

// Source is all that Watch needs. *RMS has it, and a test can have one of its own.
type Source interface {
	Routers(ctx context.Context) ([]Router, error)
}

// Watch gives update the routers at once and then every interval, until ctx is done. When a round fails, it
// says so in the log, and what update got the last time stays in place. A round has the interval to get its
// answer, so one that never comes does not stop the next.
func Watch(ctx context.Context, source Source, interval time.Duration, logger *slog.Logger, update func([]Router)) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		round, cancel := context.WithTimeout(ctx, interval)
		routers, err := source.Routers(round)
		cancel()
		if err != nil {
			logger.Warn("the routers could not be read", "error", err)
		} else {
			update(routers)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
