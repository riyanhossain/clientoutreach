package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

// runFleet runs the fleet service until SIGINT or SIGTERM.
func runFleet() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	cfg, err := fleetConfig()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := fleetapp.New(ctx, cfg, clock.Real{}, &http.Client{})
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Run(ctx, fleetweb.New(a, clock.Real{}))
}

// fleetConfig reads the fleet's settings from the environment, with the
// defaults of architecture-fleet §2.
func fleetConfig() (fleetapp.Config, error) {
	cfg := fleetapp.Config{
		Addr:       envOr("OUTREACH_FLEET_ADDR", "127.0.0.1:7878"),
		APIAddr:    envOr("OUTREACH_FLEET_API_ADDR", "0.0.0.0:7870"),
		DataDir:    envOr("OUTREACH_FLEET_DATA_DIR", "/data"),
		Token:      os.Getenv("OUTREACH_FLEET_TOKEN"),
		DockerHost: envOr("DOCKER_HOST", "tcp://docker-proxy:2375"),
		Container:  os.Getenv("OUTREACH_CONTAINER") == "1",
	}
	if cfg.Token == "" {
		return fleetapp.Config{}, fmt.Errorf("OUTREACH_FLEET_TOKEN is not set; the fleet and its bots need a shared token")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
