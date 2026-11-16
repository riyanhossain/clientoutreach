package main

import (
	"fmt"
	"strings"
	"testing"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

// The fleet command passes the real fleet service to the screens.
var _ fleetweb.App = (*fleetapp.App)(nil)

func TestFleetRequiresEveryBotToken(t *testing.T) {
	// An older install's shared token is no longer read, so it stands in for none.
	t.Setenv("OUTREACH_FLEET_TOKEN", "old-shared-token")
	for missing := 1; missing <= 5; missing++ {
		t.Run(fmt.Sprintf("bot %d", missing), func(t *testing.T) {
			values := []string{"old-shared-token"}
			for slot := 1; slot <= 5; slot++ {
				v := ""
				if slot != missing {
					v = fmt.Sprintf("bot-%d-token-value", slot)
					values = append(values, v)
				}
				t.Setenv(fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", slot), v)
			}

			err := runFleet()

			name := fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", missing)
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("runFleet = %v, want an error naming %s", err, name)
			}
			for _, v := range values {
				if strings.Contains(err.Error(), v) {
					t.Errorf("the error shows a token's value: %v", err)
				}
			}
		})
	}
}

func TestFleetConfigAppliesDefaults(t *testing.T) {
	for _, key := range []string{"OUTREACH_FLEET_ADDR", "OUTREACH_FLEET_API_ADDR", "OUTREACH_FLEET_DATA_DIR",
		"DOCKER_HOST", "OUTREACH_CONTAINER"} {
		t.Setenv(key, "")
	}
	want := fleetapp.Config{Addr: "127.0.0.1:7878", APIAddr: "0.0.0.0:7870", DataDir: "/data",
		DockerHost: "tcp://docker-proxy:2375"}
	for slot := 1; slot <= 5; slot++ {
		want.Tokens[slot-1] = fmt.Sprintf("test-bot-%d-token", slot)
		t.Setenv(fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", slot), want.Tokens[slot-1])
	}

	if cfg := fleetConfig(); cfg != want {
		t.Errorf("fleetConfig = %+v, want %+v", cfg, want)
	}
}
