// Package app builds every package and runs them until shutdown.
package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

// Run builds the application and blocks until ctx is cancelled. Cancellation
// is a normal shutdown, so it returns nil.
func Run(ctx context.Context, cfg config.Config) error {
	if _, err := build(ctx, cfg); err != nil {
		return fmt.Errorf("building app: %w", err)
	}
	slog.InfoContext(ctx, "outreach started", "addr", cfg.Addr, "data_dir", cfg.DataDir)
	<-ctx.Done()
	return nil
}
