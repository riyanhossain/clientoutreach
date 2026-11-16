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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := fleetapp.New(ctx, fleetConfig(), clock.Real{}, &http.Client{})
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Run(ctx, fleetweb.New(a, clock.Real{}))
}

// fleetConfig reads the fleet's settings from the environment, with the
// defaults of architecture-fleet §2. fleetapp.New refuses a missing token.
func fleetConfig() fleetapp.Config {
	cfg := fleetapp.Config{
		Addr:       envOr("OUTREACH_FLEET_ADDR", "127.0.0.1:7878"),
		APIAddr:    envOr("OUTREACH_FLEET_API_ADDR", "0.0.0.0:7870"),
		DataDir:    envOr("OUTREACH_FLEET_DATA_DIR", "/data"),
		DockerHost: envOr("DOCKER_HOST", "tcp://docker-proxy:2375"),
		Container:  os.Getenv("OUTREACH_CONTAINER") == "1",
	}
	for i := range cfg.Tokens {
		cfg.Tokens[i] = os.Getenv(fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", i+1))
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
