package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

func TestLoadDefaultsToApplicationSupport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OUTREACH_DATA_DIR", "")
	t.Setenv("OUTREACH_ADDR", "")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := filepath.Join("Library", "Application Support", "Outreach")
	if !strings.HasSuffix(cfg.DataDir, want) {
		t.Errorf("DataDir = %q, want suffix %q", cfg.DataDir, want)
	}
	info, err := os.Stat(cfg.DataDir)
	if err != nil {
		t.Fatalf("data directory not created: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("data directory mode = %o, want 700", got)
	}
}

func TestLoadDerivesPathsAndAddrDefaults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	t.Setenv("OUTREACH_DATA_DIR", dir)
	t.Setenv("OUTREACH_ADDR", "")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := config.Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"),
		Addr:        "127.0.0.1:7878",
	}
	if cfg != want {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
}

func TestConfigReadsPostizAPI(t *testing.T) {
	for _, want := range []string{"http://postiz:5000/api/public/v1", ""} {
		t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
		t.Setenv("OUTREACH_ADDR", "")
		t.Setenv("OUTREACH_POSTIZ_API", want)

		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.PostizAPI != want {
			t.Errorf("PostizAPI = %q, want %q", cfg.PostizAPI, want)
		}
	}
}

func TestLoadRejectsNonLoopbackAddr(t *testing.T) {
	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"0.0.0.0:7878", true},
		{"192.0.2.10:7878", true},
		{"example.com:7878", true},
		{"[::]:7878", true},
		{"127.0.0.1:9000", false},
		{"localhost:9000", false},
		{"[::1]:9000", false},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
			t.Setenv("OUTREACH_ADDR", tt.addr)

			cfg, err := config.Load()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Load accepted %q, want error", tt.addr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load rejected %q: %v", tt.addr, err)
			}
			if cfg.Addr != tt.addr {
				t.Errorf("Addr = %q, want %q", cfg.Addr, tt.addr)
			}
		})
	}
}

func TestLoadReadsTheCompanyDomain(t *testing.T) {
	for set, want := range map[string]string{"Example.ORG": "example.org", "www.example.org.": "example.org", "": ""} {
		t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
		t.Setenv("OUTREACH_ADDR", "")
		t.Setenv("OUTREACH_COMPANY_DOMAIN", set)

		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load with %q: %v", set, err)
		}
		if cfg.CompanyDomain != want {
			t.Errorf("CompanyDomain from %q = %q, want %q", set, cfg.CompanyDomain, want)
		}
	}
}

// A company domain that is set but unreadable stops the start, rather than
// running as if none were set.
func TestLoadRefusesACompanyDomainThatIsNotADomain(t *testing.T) {
	t.Setenv("OUTREACH_DATA_DIR", t.TempDir())
	t.Setenv("OUTREACH_ADDR", "")
	t.Setenv("OUTREACH_COMPANY_DOMAIN", "not a domain")

	if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "OUTREACH_COMPANY_DOMAIN") {
		t.Errorf("Load = %v, want an error naming OUTREACH_COMPANY_DOMAIN", err)
	}
}
