package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/linkedin"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

// runFleet runs the fleet service until SIGINT or SIGTERM.
func runFleet() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, keys, err := newFleetApp(ctx)
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Run(ctx, fleetweb.New(a, clock.Real{}, keys, http.DefaultTransport))
}

func newFleetApp(ctx context.Context) (*fleetapp.App, fleetweb.Keys, error) {
	keys, err := ownerKeys()
	if err != nil {
		return nil, keys, err
	}
	cfg := fleetConfig()
	cfg.BrowserKeys = keys.Browsers
	cfg.Networks = []browser.Network{linkedin.New()}
	a, err := fleetapp.New(ctx, cfg, clock.Real{}, &http.Client{})
	if err != nil {
		return nil, keys, err
	}
	return a, keys, nil
}

// ownerKeys reads the fleet's own owner key, each bot's owner key, and each
// browser environment's view key (architecture-fleet §2, §16.2). The fleet
// refuses to start without any of them: without its own, its screens would
// open for a container that reaches the published ports.
func ownerKeys() (fleetweb.Keys, error) {
	keys := fleetweb.Keys{Fleet: os.Getenv("OUTREACH_OWNER_KEY")}
	if keys.Fleet == "" {
		return keys, errors.New("OUTREACH_OWNER_KEY is not set; the fleet needs its own owner key")
	}
	for i := range keys.Bots {
		name := fmt.Sprintf("OUTREACH_BOT_%d_OWNER_KEY", i+1)
		if keys.Bots[i] = os.Getenv(name); keys.Bots[i] == "" {
			return keys, fmt.Errorf("%s is not set; the fleet needs each bot's owner key", name)
		}
	}
	for i := range keys.Browsers {
		name := fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", i+1)
		if keys.Browsers[i] = os.Getenv(name); keys.Browsers[i] == "" {
			return keys, fmt.Errorf("%s is not set; the fleet needs each browser's view key", name)
		}
	}
	return keys, nil
}

// fleetConfig reads the fleet's settings from the environment, with the
// defaults of architecture-fleet §2. fleetapp.New refuses a missing token.
func fleetConfig() fleetapp.Config {
	cfg := fleetapp.Config{
		Addr:          envOr("OUTREACH_FLEET_ADDR", "127.0.0.1:7878"),
		APIAddr:       envOr("OUTREACH_FLEET_API_ADDR", "0.0.0.0:7870"),
		DataDir:       envOr("OUTREACH_FLEET_DATA_DIR", "/data"),
		DockerHost:    envOr("DOCKER_HOST", "tcp://docker-proxy:2375"),
		Container:     os.Getenv("OUTREACH_CONTAINER") == "1",
		PostizUI:      os.Getenv("OUTREACH_POSTIZ_UI"),
		PublishingDir: os.Getenv("OUTREACH_PUBLISHING_DIR"),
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
