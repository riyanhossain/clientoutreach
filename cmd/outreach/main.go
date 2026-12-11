// Command outreach is the client outreach service: every agent, the API and
// the web app in one process.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	flag.Usage = usage
	flag.Parse()

	switch flag.Arg(0) {
	case "serve":
		if err := serve(); err != nil {
			slog.Error("serve failed", "err", err)
			os.Exit(1)
		}
	case "version":
		fmt.Println(version)
	case "healthcheck":
		if err := healthcheck(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "outreach healthcheck:", err)
			os.Exit(1)
		}
	case "setup-link":
		if err := setupLink(context.Background(), os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "outreach setup-link:", err)
			os.Exit(1)
		}
	case "reset-password":
		if err := resetPassword(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "outreach reset-password:", err)
			os.Exit(1)
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: outreach <command>

commands:
  serve               run every agent, the API and the web app
  version             print the version
  healthcheck         exit 0 if the service on this machine answers /healthz
  setup-link          print the one-time link that creates the owner account
  reset-password      set a new owner password and sign out every browser`)
}

// healthcheck asks the service on this machine for /healthz, so the image's
// HEALTHCHECK needs neither a shell nor curl. An unspecified listen host such
// as 0.0.0.0 is reached on loopback.
func healthcheck(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return fmt.Errorf("reading address %q: %w", cfg.Addr, err)
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("building request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("asking /healthz: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz answered %s", resp.Status)
	}
	return nil
}
