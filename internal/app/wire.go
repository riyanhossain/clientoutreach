// wire.go is an append-only registry. Each task adds its own constructor call,
// job handlers and schedules to build, and never reorders or removes existing
// lines, so parallel tasks merge cleanly.

package app

import (
	"context"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

// App holds every constructed package that serve runs.
type App struct{}

func build(ctx context.Context, cfg config.Config) (*App, error) {
	a := &App{}
	return a, nil
}
