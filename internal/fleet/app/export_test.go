package app

import (
	"context"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// Prepare runs the start steps Run takes before it serves.
func Prepare(ctx context.Context, a *App) error { return a.Prepare(ctx) }

// PollOnce runs one poll round, as Run does every 30 seconds.
func PollOnce(ctx context.Context, a *App) { a.pollRound(ctx) }

// SetHealthWait shortens how long CreateBot waits for /healthz, and how often
// it asks, so a test of an unhealthy container does not take a minute.
func SetHealthWait(a *App, wait, every time.Duration) { a.healthWait, a.healthEvery = wait, every }

// Store gives tests the fleet's register.
func Store(a *App) *fleet.Store { return a.store }

// SetInstanceTimeouts shortens how long a call to an instance, and a
// connection test, may take, so a test of a slow bot takes milliseconds.
func SetInstanceTimeouts(a *App, call, connect time.Duration) {
	a.instanceTimeout, a.connectTimeout = call, connect
}

// InstanceTimeouts returns how long a call to an instance, and a connection
// test, may take.
func InstanceTimeouts(a *App) (call, connect time.Duration) {
	return a.instanceTimeout, a.connectTimeout
}
