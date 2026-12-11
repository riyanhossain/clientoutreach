// Package config resolves the data directory, the listen address, the
// secrets file and the company domain from the environment.
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

const defaultAddr = "127.0.0.1:7878"

// Config holds the paths and listen address the program runs with. Container
// is true when OUTREACH_CONTAINER=1, which lets Addr be any address. Version
// is the build's version; main sets it, Load leaves it empty. PostizAPI is
// Postiz's public API as the service reaches it, empty when nothing
// publishes. Registry is an agent's in-process registry client, bound to its
// ID (R8-2): the host sets it for each agent, Load never does.
// CompanyDomain is the owner's company domain, which outreach never sends
// from (architecture-r9 §8.1); "" when none is set.
type Config struct {
	DataDir, DBPath, SecretsPath, Addr string
	Container                          bool
	Version                            string
	PostizAPI                          string
	Registry                           fleetclient.Client
	CompanyDomain                      string
}

// Load reads OUTREACH_CONTAINER, OUTREACH_DATA_DIR, OUTREACH_ADDR,
// OUTREACH_SECRETS, OUTREACH_POSTIZ_API, OUTREACH_COMPANY_DOMAIN and, in a
// container, TZ; applies the defaults; and creates the data directory with
// mode 0700 if it is missing. A company domain that is set but is not a
// domain is an error, so the guard never runs without the domain it was
// given.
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
	company := os.Getenv("OUTREACH_COMPANY_DOMAIN")
	companyDomain := leads.NormalizeDomain(company)
	if company != "" && companyDomain == "" {
		return Config{}, fmt.Errorf("OUTREACH_COMPANY_DOMAIN %q is not a domain; set it to a name such as example.com", company)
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
		DataDir:       dir,
		DBPath:        filepath.Join(dir, "outreach.db"),
		SecretsPath:   secrets,
		Addr:          addr,
		Container:     container,
		PostizAPI:     os.Getenv("OUTREACH_POSTIZ_API"),
		CompanyDomain: companyDomain,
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
