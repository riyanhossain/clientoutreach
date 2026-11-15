// Command outreach is the client outreach bot.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/riyanhossain/clientoutreach/internal/app"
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
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: outreach <command>

commands:
  serve     run the job runner and dashboard
  version   print the version`)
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
