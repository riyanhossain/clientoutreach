package config_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

func TestLoadAllowsAnyAddrInContainer(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:7878", "[::]:7878", "192.0.2.10:7878"} {
		t.Run(addr, func(t *testing.T) {
			t.Setenv("OUTREACH_CONTAINER", "1")
			t.Setenv("TZ", "America/Chicago")
			t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
			t.Setenv("OUTREACH_ADDR", addr)

			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load rejected %q in a container: %v", addr, err)
			}
			if cfg.Addr != addr || !cfg.Container {
				t.Errorf("Load() = Addr %q, Container %v; want %q, true", cfg.Addr, cfg.Container, addr)
			}
		})
	}
}

func TestLoadStillRejectsNonLoopbackOutsideContainer(t *testing.T) {
	for _, flag := range []string{"", "0", "true"} {
		t.Run("OUTREACH_CONTAINER="+flag, func(t *testing.T) {
			t.Setenv("OUTREACH_CONTAINER", flag)
			t.Setenv("TZ", "America/Chicago")
			t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
			t.Setenv("OUTREACH_ADDR", "0.0.0.0:7878")

			if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "loopback") {
				t.Errorf("Load() error = %v, want a loopback error", err)
			}
		})
	}
}

func TestLoadSecretsPathFromEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot-1.env")
	t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
	t.Setenv("OUTREACH_ADDR", "")
	t.Setenv("OUTREACH_SECRETS", path)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SecretsPath != path {
		t.Errorf("SecretsPath = %q, want %q", cfg.SecretsPath, path)
	}
}

func TestLoadRequiresTimeZoneInContainer(t *testing.T) {
	tests := []struct {
		tz      string
		wantErr bool
	}{
		{"", true},
		{"Mars/Phobos", true},
		{"America/Chicago", false},
	}
	for _, tt := range tests {
		t.Run("TZ="+tt.tz, func(t *testing.T) {
			t.Setenv("OUTREACH_CONTAINER", "1")
			t.Setenv("TZ", tt.tz)
			t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
			t.Setenv("OUTREACH_ADDR", "0.0.0.0:7878")

			_, err := config.Load()
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("Load with TZ=%q: %v", tt.tz, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "TZ=") {
				t.Errorf("Load with TZ=%q = %v, want an error naming the TZ= fix", tt.tz, err)
			}
		})
	}
}
