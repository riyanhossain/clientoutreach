// Package app is what remains of the fleet service once agents run
// in-process (architecture-web §6.3): the browser environments and their
// leases, social publishing, and the container sampler. Agents reach its
// browser calls through fleetclient.Local.
package app

import (
	"net/http"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/lease"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
	"github.com/riyanhossain/clientoutreach/internal/fleet/sampler"
)

// Config is what the fleet service runs with (architecture-fleet §2).
type Config struct {
	DockerHost      string    // DOCKER_HOST: the Docker Engine API, through docker-proxy
	PostizUI        string    // OUTREACH_POSTIZ_UI: Postiz's interface as the fleet reaches it
	PostizPublicURL string    // OUTREACH_POSTIZ_PUBLIC_URL: Postiz's public origin
	PublishingDir   string    // OUTREACH_PUBLISHING_DIR: where the fleet writes postiz.env
	BrowserKeys     [5]string // OUTREACH_BROWSER_1_KEY … _5_KEY: BrowserKeys[n-1] is browser-n's view key

	Networks []browser.Network // the networks a browser can drive (architecture-fleet §16.1)
	Dialer   browser.Dialer    // opens tabs in the browsers; nil: browser.NewDialer with BrowserKeys
}

// App is the fleet service.
type App struct {
	cfg       Config
	clock     clock.Clock
	store     *fleet.Store
	docker    *docker.Client
	sampler   *sampler.Sampler
	publisher *publish.Service
	leases    *lease.Manager
	dialer    browser.Dialer

	// lifecycle makes environment changes run one at a time, so two creates
	// never take the same free slot.
	lifecycle sync.Mutex

	mu         sync.Mutex
	containers map[string]string // container name → Docker's state, as last listed
}

// New builds the fleet service over the registry st. hc reaches the Docker
// Engine API and the browsers; it needs no timeout, since every call sets its
// own.
func New(cfg Config, st *fleet.Store, c clock.Clock, hc *http.Client) *App {
	dc := docker.New(cfg.DockerHost, hc)
	dialer := cfg.Dialer
	if dialer == nil {
		dialer = browser.NewDialer(hc, func(env int) string { return cfg.BrowserKeys[env-1] })
	}
	return &App{
		cfg: cfg, clock: c, store: st, docker: dc,
		sampler:    sampler.New(st, dc, c),
		publisher:  publish.New(dc, cfg.PublishingDir, cfg.PostizUI, cfg.PostizPublicURL, hc, st, c),
		leases:     lease.New(c),
		dialer:     dialer,
		containers: map[string]string{},
	}
}
