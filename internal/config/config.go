// Package config resolves the data directory, the listen address and the
// secrets file from the environment.
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const defaultAddr = "127.0.0.1:7878"

// Config holds the paths and listen address the program runs with. Container
// is true when OUTREACH_CONTAINER=1, which lets Addr be any address. Version
// is the build's version; main sets it, Load leaves it empty. PostizAPI is
// Postiz's public API as this bot reaches it, empty when the bot does not
// publish. AgentID and Registry are the agent's identity and its in-process
// registry client, bound to that ID; Load sets neither, and without a
// Registry the agent works alone.
type Config struct {
	DataDir, DBPath, SecretsPath, Addr string
	Container                          bool
	Version                            string
	PostizAPI                          string
	AgentID                            string
	Registry                           fleetclient.Client
}

// Load reads OUTREACH_CONTAINER, OUTREACH_DATA_DIR, OUTREACH_ADDR,
// OUTREACH_SECRETS, OUTREACH_POSTIZ_API and, in a container, TZ; applies the
// defaults; and creates the data directory with mode 0700 if it is missing.
func Load() (Config, error) {
	container := os.Getenv("OUTREACH_CONTAINER") == "1"
	addr := os.Getenv("OUTREACH_ADDR")
	if addr == "" {
		addr = defaultAddr
	}
	var err error
	if container {
		err = checkTimeZone(os.Getenv("TZ"))
	} else {
		err = checkLoopback(addr)
	}
	if err != nil {
		return Config{}, err
	}

	dir := os.Getenv("OUTREACH_DATA_DIR")
	if dir == "" && container {
		dir = "/data"
	}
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

	secrets := os.Getenv("OUTREACH_SECRETS")
	if secrets == "" {
		secrets = filepath.Join(dir, "secrets.env")
	}

	return Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "outreach.db"),
		SecretsPath: secrets,
		Addr:        addr,
		Container:   container,
		PostizAPI:   os.Getenv("OUTREACH_POSTIZ_API"),
	}, nil
}

// checkTimeZone refuses a container without a valid TZ: Go reads TZ for
// time.Local, and a container without it runs in UTC, so working hours set to
// "Local" would follow UTC instead of the owner's zone.
func checkTimeZone(tz string) error {
	const fix = "set TZ to the owner's time zone, such as TZ=America/Chicago"
	if tz == "" {
		return fmt.Errorf("TZ is not set; %s", fix)
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("TZ %q is not a known time zone; %s", tz, fix)
	}
	return nil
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
