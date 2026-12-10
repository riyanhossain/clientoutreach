// Command outreach is the client outreach bot.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/service"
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
	case "fleet":
		if err := runFleet(); err != nil {
			slog.Error("fleet failed", "err", err)
			os.Exit(1)
		}
	case "version":
		fmt.Println(version)
	case "healthcheck":
		if err := healthcheck(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "outreach healthcheck:", err)
			os.Exit(1)
		}
	case "service":
		if err := runService(flag.Arg(1)); err != nil {
			fmt.Fprintln(os.Stderr, "outreach service:", err)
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
  serve               run the job runner and dashboard
  fleet               run the fleet service: the bot register, shared lists and main screen
  version             print the version
  healthcheck         exit 0 if this machine's dashboard answers /healthz
  service install     start outreach serve at login (macOS)
  service uninstall   stop it and remove the login agent
  service status      say whether the login agent is loaded and running
  setup-link          print the one-time link that creates the owner account
  reset-password      set a new owner password and sign out every browser`)
}

func serve() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	cfg.Version = version

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.Run(ctx, cfg)
}

// healthcheck asks the dashboard on this machine for /healthz, so the image's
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

func runService(command string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("not supported on %s; the login agent uses macOS launchd", runtime.GOOS)
	}
	s, err := newService()
	if err != nil {
		return err
	}
	ctx := context.Background()

	switch command {
	case "install":
		if err := s.Install(ctx); err != nil {
			return err
		}
		fmt.Println("Installed: outreach serve starts now and at every login.\nLogs:", s.LogPath())
	case "uninstall":
		if err := s.Uninstall(ctx); err != nil {
			return err
		}
		fmt.Println("Uninstalled: outreach serve is stopped and no longer starts at login.")
	case "status":
		st, err := s.Status(ctx)
		if err != nil {
			return err
		}
		switch {
		case st.Running:
			fmt.Println("Loaded and running.")
		case st.Loaded:
			fmt.Println("Loaded, not running. Logs:", s.LogPath())
		default:
			fmt.Println("Not loaded.")
		}
	default:
		flag.Usage()
		return errors.New("want install, uninstall or status")
	}
	return nil
}

// newService points the agent at this binary and the data directory serve
// would use now. Both paths are made absolute because launchd starts the job
// from /, where a relative path would point somewhere else.
func newService() (*service.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	dataDir, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolving data directory: %w", err)
	}
	bin, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding this binary: %w", err)
	}
	if bin, err = filepath.EvalSymlinks(bin); err != nil {
		return nil, fmt.Errorf("finding this binary: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding home directory: %w", err)
	}
	return service.New(home, bin, dataDir, os.Getuid(), launchctl), nil
}

func launchctl(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
}
