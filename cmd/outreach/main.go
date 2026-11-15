// Command outreach is the client outreach bot.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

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
	case "version":
		fmt.Println(version)
	case "service":
		if err := runService(flag.Arg(1)); err != nil {
			fmt.Fprintln(os.Stderr, "outreach service:", err)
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
  version             print the version
  service install     start outreach serve at login (macOS)
  service uninstall   stop it and remove the login agent
  service status      say whether the login agent is loaded and running`)
}

func serve() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.Run(ctx, cfg)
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
