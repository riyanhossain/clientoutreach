package main

import (
	"fmt"
	"net/http"
	"os"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/linkedin"
)

// newFleetApp builds what remains of the fleet service over the registry:
// the browser environments and their leases, publishing and the container
// sampler.
func newFleetApp(reg *fleet.Store, keys [5]string) *fleetapp.App {
	cfg := fleetConfig()
	cfg.BrowserKeys = keys
	cfg.Networks = []browser.Network{linkedin.New()}
	return fleetapp.New(cfg, reg, clock.Real{}, &http.Client{})
}

// browserKeys reads each browser environment's view key (architecture-fleet
// §16.2). In a container the service refuses to start without any of them;
// outside one, as with make run, there are no browsers to reach.
func browserKeys(container bool) ([5]string, error) {
	var keys [5]string
	for i := range keys {
		name := fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", i+1)
		if keys[i] = os.Getenv(name); keys[i] == "" && container {
			return keys, fmt.Errorf("%s is not set; the service needs each browser's view key", name)
		}
	}
	return keys, nil
}

// fleetConfig reads the browser and publishing settings from the
// environment, with the defaults of architecture-fleet §2.
func fleetConfig() fleetapp.Config {
	return fleetapp.Config{
		DockerHost:      envOr("DOCKER_HOST", "tcp://docker-proxy:2375"),
		PostizUI:        os.Getenv("OUTREACH_POSTIZ_UI"),
		PostizPublicURL: envOr("OUTREACH_POSTIZ_PUBLIC_URL", "http://localhost:7809"),
		PublishingDir:   os.Getenv("OUTREACH_PUBLISHING_DIR"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
