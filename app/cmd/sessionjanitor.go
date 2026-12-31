package cmd

import (
	"context"
	"log/slog"
	"time"
)

// sessionPurgeInterval is how often the janitor removes expired sessions. It
// is hygiene only: the registry already deletes an expired session when a
// request presents it, so this catches the ones nobody comes back to.
const sessionPurgeInterval = time.Hour

// expiredSessionPurger removes expired sessions; *session.Service satisfies it.
type expiredSessionPurger interface {
	PurgeExpired() (int, error)
}

// runSessionJanitor purges expired sessions once at start and then every
// interval until ctx ends. A failed purge is logged and the loop goes on. l
// may be nil.
func runSessionJanitor(ctx context.Context, purger expiredSessionPurger, every time.Duration, l *slog.Logger) {
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	l = l.With(slog.String("component", "sessions"))
	purge := func() {
		n, err := purger.PurgeExpired()
		if err != nil {
			l.Warn("could not purge expired sessions", slog.String("error", err.Error()))
			return
		}
		if n > 0 {
			l.Debug("purged expired sessions", slog.Int("count", n))
		}
	}

	purge()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purge()
		}
	}
}
