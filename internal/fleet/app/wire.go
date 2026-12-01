// Package app builds the fleet service: it serves the internal API and the
// main screen, samples the containers, polls every bot's summary and runs the
// bot lifecycle (architecture-fleet §4).
package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/lease"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
	"github.com/riyanhossain/clientoutreach/internal/fleet/sampler"
)

// healthWait is how long CreateBot waits for a new bot's /healthz.
const healthWait = 60 * time.Second

// Config is what the fleet service runs with (architecture-fleet §2).
type Config struct {
	Addr          string    // OUTREACH_FLEET_ADDR: the main screen
	APIAddr       string    // OUTREACH_FLEET_API_ADDR: the internal API
	DataDir       string    // OUTREACH_FLEET_DATA_DIR: where fleet.db lives
	Tokens        [5]string // OUTREACH_BOT_1_TOKEN … OUTREACH_BOT_5_TOKEN: Tokens[n-1] is bot n's own
	DockerHost    string    // DOCKER_HOST: the Docker Engine API, through docker-proxy
	Container     bool      // OUTREACH_CONTAINER=1: the main screen may listen beyond loopback
	PostizUI      string    // OUTREACH_POSTIZ_UI: Postiz's interface as the fleet reaches it
	PublishingDir string    // OUTREACH_PUBLISHING_DIR: where the fleet writes postiz.env
	BrowserKeys   [5]string // OUTREACH_BROWSER_1_KEY … _5_KEY: BrowserKeys[n-1] is browser-n's view key

	Networks []browser.Network // the networks a browser can drive (architecture-fleet §16.1)
	Dialer   browser.Dialer    // opens tabs in the browsers; nil: browser.NewDialer with BrowserKeys
}

// App is the fleet service.
type App struct {
	cfg       Config
	clock     clock.Clock
	hc        *http.Client
	store     *fleet.Store
	docker    *docker.Client
	sampler   *sampler.Sampler
	publisher *publish.Service
	leases    *lease.Manager
	dialer    browser.Dialer

	healthWait, healthEvery time.Duration
	// instanceTimeout bounds a call to an instance; connectTimeout bounds a
	// connection call, which tests a model or a mailbox.
	instanceTimeout, connectTimeout time.Duration

	// lifecycle makes lifecycle calls run one at a time, so two creates never
	// take the same free slot.
	lifecycle sync.Mutex

	mu           sync.Mutex
	containers   map[string]string      // container name → Docker's state, as last listed
	instances    map[int]*instanceState // by slot: what the poller last heard
	botAddrs     map[netip.Addr]bool    // every bot container address listed since start
	browserAddrs map[netip.Addr]bool    // every browser environment address listed since start
}

// New opens fleet.db in cfg.DataDir and builds the fleet service. hc reaches
// both the Docker Engine API and the instances; it needs no timeout, since
// every call sets its own.
func New(ctx context.Context, cfg Config, c clock.Clock, hc *http.Client) (*App, error) {
	for i, tok := range cfg.Tokens {
		if tok == "" {
			return nil, fmt.Errorf("OUTREACH_BOT_%d_TOKEN is not set; the fleet needs each bot's own token", i+1)
		}
	}
	if !cfg.Container && !isLoopback(cfg.Addr) {
		return nil, fmt.Errorf("main screen address %q: must be a loopback host and port, such as 127.0.0.1:7878", cfg.Addr)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the fleet's data directory: %w", err)
	}
	st, err := fleet.Open(ctx, filepath.Join(cfg.DataDir, "fleet.db"), c)
	if err != nil {
		return nil, err
	}
	dc := docker.New(cfg.DockerHost, hc)
	dialer := cfg.Dialer
	if dialer == nil {
		dialer = browser.NewDialer(hc, func(env int) string { return cfg.BrowserKeys[env-1] })
	}
	return &App{
		cfg: cfg, clock: c, hc: hc, store: st, docker: dc,
		sampler:    sampler.New(st, dc, c),
		publisher:  publish.New(dc, cfg.PublishingDir, cfg.PostizUI, hc, st, c),
		leases:     lease.New(c),
		dialer:     dialer,
		healthWait: healthWait, healthEvery: time.Second,
		instanceTimeout: instanceTimeout, connectTimeout: connectTimeout,
		containers:   map[string]string{},
		instances:    map[int]*instanceState{},
		botAddrs:     map[netip.Addr]bool{},
		browserAddrs: map[netip.Addr]bool{},
	}, nil
}

// Close closes fleet.db.
func (a *App) Close() error { return a.store.Close() }

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}
