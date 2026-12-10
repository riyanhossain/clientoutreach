package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

func TestFleetConfigAppliesDefaults(t *testing.T) {
	for _, key := range []string{"DOCKER_HOST", "OUTREACH_POSTIZ_UI", "OUTREACH_PUBLISHING_DIR"} {
		t.Setenv(key, "")
	}
	want := fleetapp.Config{DockerHost: "tcp://docker-proxy:2375"}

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

// setBrowserKeys gives the fleet every browser view key and returns their values.
func setBrowserKeys(t *testing.T) []string {
	t.Helper()
	var values []string
	for i := range 5 {
		v := fmt.Sprintf("browser-key-value-%d", i+1)
		t.Setenv(fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", i+1), v)
		values = append(values, v)
	}
	return values
}

func TestFleetRefusesToStartWithoutBrowserKeys(t *testing.T) {
	for i := range 5 {
		missing := fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", i+1)
		t.Run(missing, func(t *testing.T) {
			values := setBrowserKeys(t)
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

func TestFleetRegistersLinkedIn(t *testing.T) {
	t.Setenv("OUTREACH_FLEET_DATA_DIR", t.TempDir())
	st, err := openRegistry(t.Context())
	if err != nil {
		t.Fatalf("openRegistry: %v", err)
	}
	defer st.Close()

	a := newFleetApp(st, [5]string{"k1", "k2", "k3", "k4", "k5"})

	if got := a.Networks(); !slices.Equal(got, []string{"linkedin"}) {
		t.Errorf("Networks = %v, want [linkedin]", got)
	}
}
