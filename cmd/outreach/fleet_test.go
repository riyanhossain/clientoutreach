package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

func TestFleetConfigAppliesDefaults(t *testing.T) {
	for _, key := range []string{"DOCKER_HOST", "OUTREACH_POSTIZ_UI", "OUTREACH_POSTIZ_PUBLIC_URL", "OUTREACH_PUBLISHING_DIR"} {
		t.Setenv(key, "")
	}
	want := fleetapp.Config{
		DockerHost:      "tcp://docker-proxy:2375",
		PostizPublicURL: "http://localhost:7809",
	}

	if cfg := fleetConfig(); !reflect.DeepEqual(cfg, want) {
		t.Errorf("fleetConfig = %+v, want %+v", cfg, want)
	}
}

func TestFleetConfigReadsPublishingEnv(t *testing.T) {
	t.Setenv("OUTREACH_POSTIZ_UI", "http://postiz:5000")
	t.Setenv("OUTREACH_POSTIZ_PUBLIC_URL", "https://postiz.example.com")
	t.Setenv("OUTREACH_PUBLISHING_DIR", "/publishing")

	cfg := fleetConfig()
	if cfg.PostizUI != "http://postiz:5000" || cfg.PostizPublicURL != "https://postiz.example.com" || cfg.PublishingDir != "/publishing" {
		t.Errorf("publishing config = (%q, %q, %q), want (http://postiz:5000, https://postiz.example.com, /publishing)",
			cfg.PostizUI, cfg.PostizPublicURL, cfg.PublishingDir)
	}
}

// setBrowserKeys gives the service every browser view key and returns their values.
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

func TestContainerRefusesToStartWithoutBrowserKeys(t *testing.T) {
	for i := range 5 {
		missing := fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", i+1)
		t.Run(missing, func(t *testing.T) {
			values := setBrowserKeys(t)
			t.Setenv(missing, "")

			_, err := browserKeys(true)

			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Fatalf("browserKeys = %v, want an error naming %s", err, missing)
			}
			for _, v := range values {
				if strings.Contains(err.Error(), v) {
					t.Errorf("the error shows a key's value: %v", err)
				}
			}
			if _, err := browserKeys(false); err != nil {
				t.Errorf("outside a container browserKeys = %v, want no error", err)
			}
		})
	}
}

func TestFleetRegistersLinkedIn(t *testing.T) {
	st, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "outreach.db"), clock.Real{})
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	defer st.Close()

	a := newFleetApp(st, [5]string{"k1", "k2", "k3", "k4", "k5"})

	if got := a.Networks(); !slices.Equal(got, []string{"linkedin"}) {
		t.Errorf("Networks = %v, want [linkedin]", got)
	}
}
