package main

import (
	"strings"
	"testing"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

// The fleet command passes the real fleet service to the screens.
var _ fleetweb.App = (*fleetapp.App)(nil)

func TestFleetCommandRequiresToken(t *testing.T) {
	t.Setenv("OUTREACH_FLEET_TOKEN", "")

	err := runFleet()

	if err == nil || !strings.Contains(err.Error(), "OUTREACH_FLEET_TOKEN") {
		t.Fatalf("runFleet = %v, want an error naming OUTREACH_FLEET_TOKEN", err)
	}
}

func TestFleetConfigAppliesDefaults(t *testing.T) {
	for _, key := range []string{"OUTREACH_FLEET_ADDR", "OUTREACH_FLEET_API_ADDR", "OUTREACH_FLEET_DATA_DIR",
		"DOCKER_HOST", "OUTREACH_CONTAINER"} {
		t.Setenv(key, "")
	}
	t.Setenv("OUTREACH_FLEET_TOKEN", "test-fleet-token")

	cfg, err := fleetConfig()
	if err != nil {
		t.Fatalf("fleetConfig: %v", err)
	}

	want := fleetapp.Config{Addr: "127.0.0.1:7878", APIAddr: "0.0.0.0:7870", DataDir: "/data",
		Token: "test-fleet-token", DockerHost: "tcp://docker-proxy:2375"}
	if cfg != want {
		t.Errorf("fleetConfig = %+v, want %+v", cfg, want)
	}
}
