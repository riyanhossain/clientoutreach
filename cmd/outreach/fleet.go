package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/linkedin"
)

// runFleet runs what remains of the fleet service until SIGINT or SIGTERM:
// the browsers' start steps and the container sampler.
func runFleet() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	keys, err := browserKeys()
	if err != nil {
		return err
	}
	st, err := openRegistry(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	return newFleetApp(st, keys).Run(ctx)
}

// openRegistry opens fleet.db in OUTREACH_FLEET_DATA_DIR, /data by default.
func openRegistry(ctx context.Context) (*fleet.Store, error) {
	dir := envOr("OUTREACH_FLEET_DATA_DIR", "/data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the fleet's data directory: %w", err)
	}
	return fleet.Open(ctx, filepath.Join(dir, "fleet.db"), clock.Real{})
}

func newFleetApp(st *fleet.Store, keys [5]string) *fleetapp.App {
	cfg := fleetConfig()
	cfg.BrowserKeys = keys
	cfg.Networks = []browser.Network{linkedin.New()}
	return fleetapp.New(cfg, st, clock.Real{}, &http.Client{})
}

// browserKeys reads each browser environment's view key (architecture-fleet
// §16.2). The fleet refuses to start without any of them.
func browserKeys() ([5]string, error) {
	var keys [5]string
	for i := range keys {
		name := fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", i+1)
		if keys[i] = os.Getenv(name); keys[i] == "" {
			return keys, fmt.Errorf("%s is not set; the fleet needs each browser's view key", name)
		}
	}
	return keys, nil
}

// fleetConfig reads the fleet's settings from the environment, with the
// defaults of architecture-fleet §2.
func fleetConfig() fleetapp.Config {
	return fleetapp.Config{
		DockerHost:    envOr("DOCKER_HOST", "tcp://docker-proxy:2375"),
		PostizUI:      os.Getenv("OUTREACH_POSTIZ_UI"),
		PublishingDir: os.Getenv("OUTREACH_PUBLISHING_DIR"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
