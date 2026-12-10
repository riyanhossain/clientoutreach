package app

import "context"

// Prepare runs the start steps Run takes before it samples.
func Prepare(ctx context.Context, a *App) error { return a.Prepare(ctx) }
