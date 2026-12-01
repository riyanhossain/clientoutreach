package main

import (
	"fmt"
	"reflect"
	"slices"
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
			values := append([]string{"old-shared-token"}, setOwnerKeys(t)...)
			values = append(values, setBrowserKeys(t)...)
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
		"DOCKER_HOST", "OUTREACH_CONTAINER", "OUTREACH_POSTIZ_UI", "OUTREACH_PUBLISHING_DIR"} {
		t.Setenv(key, "")
	}
	want := fleetapp.Config{Addr: "127.0.0.1:7878", APIAddr: "0.0.0.0:7870", DataDir: "/data",
		DockerHost: "tcp://docker-proxy:2375"}
	for slot := 1; slot <= 5; slot++ {
		want.Tokens[slot-1] = fmt.Sprintf("test-bot-%d-token", slot)
		t.Setenv(fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", slot), want.Tokens[slot-1])
	}

	if cfg := fleetConfig(); !reflect.DeepEqual(cfg, want) {
		t.Errorf("fleetConfig = %+v, want %+v", cfg, want)
	}
}

func TestFleetConfigReadsPublishingEnv(t *testing.T) {
	t.Setenv("OUTREACH_POSTIZ_UI", "http://postiz:5000")
	t.Setenv("OUTREACH_PUBLISHING_DIR", "/publishing")

	cfg := fleetConfig()
	if cfg.PostizUI != "http://postiz:5000" || cfg.PublishingDir != "/publishing" {
		t.Errorf("publishing config = (%q, %q), want (http://postiz:5000, /publishing)", cfg.PostizUI, cfg.PublishingDir)
	}
}

// ownerKeyNames are the owner keys the fleet reads: its own, then each bot's.
var ownerKeyNames = []string{"OUTREACH_OWNER_KEY", "OUTREACH_BOT_1_OWNER_KEY", "OUTREACH_BOT_2_OWNER_KEY",
	"OUTREACH_BOT_3_OWNER_KEY", "OUTREACH_BOT_4_OWNER_KEY", "OUTREACH_BOT_5_OWNER_KEY"}

// browserKeyNames are the browser view keys the fleet reads.
var browserKeyNames = []string{"OUTREACH_BROWSER_1_KEY", "OUTREACH_BROWSER_2_KEY", "OUTREACH_BROWSER_3_KEY",
	"OUTREACH_BROWSER_4_KEY", "OUTREACH_BROWSER_5_KEY"}

// setOwnerKeys gives the fleet every owner key and returns their values.
func setOwnerKeys(t *testing.T) []string {
	t.Helper()
	var values []string
	for i, name := range ownerKeyNames {
		v := fmt.Sprintf("owner-key-value-%d", i)
		t.Setenv(name, v)
		values = append(values, v)
	}
	return values
}

// setBrowserKeys gives the fleet every browser view key and returns their values.
func setBrowserKeys(t *testing.T) []string {
	t.Helper()
	var values []string
	for i, name := range browserKeyNames {
		v := fmt.Sprintf("browser-key-value-%d", i+1)
		t.Setenv(name, v)
		values = append(values, v)
	}
	return values
}

// Without its own key the fleet's screens would open for a bot reaching the
// published ports; without a bot's, that bot's dashboard would not open.
func TestFleetRequiresEveryOwnerKey(t *testing.T) {
	for _, missing := range ownerKeyNames {
		t.Run(missing, func(t *testing.T) {
			values := append(setOwnerKeys(t), setBrowserKeys(t)...)
			t.Setenv(missing, "")

			err := runFleet()

			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Fatalf("runFleet = %v, want an error naming %s", err, missing)
			}
			for _, v := range values {
				if strings.Contains(err.Error(), v) {
					t.Errorf("the error shows a key's value: %v", err)
				}
			}
		})
	}
}

func TestFleetRefusesToStartWithoutBrowserKeys(t *testing.T) {
	for _, missing := range browserKeyNames {
		t.Run(missing, func(t *testing.T) {
			values := append(setOwnerKeys(t), setBrowserKeys(t)...)
			for slot := 1; slot <= 5; slot++ {
				v := fmt.Sprintf("bot-%d-token-value", slot)
				t.Setenv(fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", slot), v)
				values = append(values, v)
			}
			t.Setenv(missing, "")

			err := runFleet()

			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Fatalf("runFleet = %v, want an error naming %s", err, missing)
			}
			for _, v := range values {
				if strings.Contains(err.Error(), v) {
					t.Errorf("the error shows a key's value: %v", err)
				}
			}
		})
	}
}

func TestOwnerKeysGiveTheScreensEachServicesKey(t *testing.T) {
	values := setOwnerKeys(t)
	browsers := setBrowserKeys(t)

	keys, err := ownerKeys()
	if err != nil {
		t.Fatalf("ownerKeys: %v", err)
	}
	want := fleetweb.Keys{Fleet: values[0], Bots: [5]string(values[1:]), Browsers: [5]string(browsers)}
	if keys != want {
		t.Errorf("ownerKeys = %+v, want %+v", keys, want)
	}
}

func TestFleetRegistersLinkedIn(t *testing.T) {
	setOwnerKeys(t)
	setBrowserKeys(t)
	for slot := 1; slot <= 5; slot++ {
		t.Setenv(fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", slot), fmt.Sprintf("bot-%d-token", slot))
	}
	t.Setenv("OUTREACH_FLEET_DATA_DIR", t.TempDir())
	t.Setenv("OUTREACH_FLEET_ADDR", "127.0.0.1:7878")

	a, _, err := newFleetApp(t.Context())
	if err != nil {
		t.Fatalf("newFleetApp: %v", err)
	}
	defer a.Close()

	if got := a.Networks(); !slices.Equal(got, []string{"linkedin"}) {
		t.Errorf("Networks = %v, want [linkedin]", got)
	}
}
