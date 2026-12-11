// Package notify is the seam for telling a host that their guest arrived.
// Version 1 ships only the seam: its one implementation writes a log line.
// Phase 2 puts Teams and email behind the same interface.
package notify

import (
	"context"
	"log/slog"
)

// Notifier is told of a visit after its check-in is committed. It must not
// block: a notification problem never delays the guest.
type Notifier interface {
	CheckedIn(ctx context.Context, visitID, site string)
}

// Log is the Notifier of version 1. It names the visit by its id and never
// by the guest's or the host's name.
type Log struct {
	Logger *slog.Logger
}

// CheckedIn writes the log line.
func (l Log) CheckedIn(ctx context.Context, visitID, site string) {
	l.Logger.InfoContext(ctx, "a host would be notified", slog.String("visit", visitID), slog.String("site", site))
}
