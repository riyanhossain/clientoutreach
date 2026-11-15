// Package config resolves the data directory, the listen address and the
// secrets file from the environment.
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
)

const defaultAddr = "127.0.0.1:7878"

// Config holds the paths and listen address the program runs with.
type Config struct{ DataDir, DBPath, SecretsPath, Addr string }

// Load reads OUTREACH_DATA_DIR and OUTREACH_ADDR, applies the defaults, and
// creates the data directory with mode 0700 if it is missing.
func Load() (Config, error) {
	addr := os.Getenv("OUTREACH_ADDR")
	if addr == "" {
		addr = defaultAddr
	}
	if err := checkLoopback(addr); err != nil {
		return Config{}, err
	}

	dir := os.Getenv("OUTREACH_DATA_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Config{}, fmt.Errorf("finding home directory: %w", err)
		}
		dir = filepath.Join(home, "Library", "Application Support", "Outreach")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Config{}, fmt.Errorf("creating data directory: %w", err)
	}

	return Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"),
		Addr:        addr,
	}, nil
}

// checkLoopback refuses any listen address another machine could reach.
// Hostnames other than localhost are rejected rather than resolved, so DNS or
// /etc/hosts cannot widen the bind.
func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("OUTREACH_ADDR %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("OUTREACH_ADDR %q is not a loopback address; use 127.0.0.1, ::1 or localhost", addr)
}
