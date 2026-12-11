// Package publish controls the optional social publishing stack (Postiz and
// its backing services): starting and stopping its containers in order,
// registering a Mastodon app on the owner's server, and writing postiz.env
// atomically for Postiz to read at start (architecture-fleet §15.3 and §15.6).
// Client IDs and secrets are write-only and never reach fleet.db, an event,
// State, a log or an error (invariant R5-6).
package publish

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
)

const (
	groupLabel      = "outreach.group"
	publishingGroup = "publishing"
	composeSvcLabel = "com.docker.compose.service"

	stageStore    = 1
	stageWorkflow = 2
	stagePostiz   = 3
)

// Docker is the container engine client as publishing uses it, satisfied by
// *docker.Client.
type Docker interface {
	List(ctx context.Context) ([]docker.Container, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Restart(ctx context.Context, name string) error
}

// Network is one social network's setup to write into postiz.env.
type Network struct {
	Name         string // "mastodon" | "linkedin"
	Server       string // mastodon: https://...
	ClientID     string
	ClientSecret string
}

// NetworkState reports whether a network is set up and when, never a client ID
// or secret (invariant R5-6).
type NetworkState struct {
	Name   string
	Server string
	Set    bool
	SetAt  time.Time
}

// State is the publishing stack's current state.
type State struct {
	Installed  bool
	On         bool
	Containers []docker.Container
	Networks   []NetworkState
}

// Service manages the optional publishing stack and its network settings.
type Service struct {
	docker          Docker
	dir             string
	uiURL           string
	postizPublicURL string
	hc              *http.Client
	store           *fleet.Store
	clock           clock.Clock

	registerTimeout time.Duration
	lookup          func(ctx context.Context, host string) ([]netip.Addr, error)

	mu sync.Mutex
}

// New returns a publishing service using d for container control, dir for
// postiz.env (OUTREACH_PUBLISHING_DIR), uiURL for Postiz's interface
// (OUTREACH_POSTIZ_UI), postizPublicURL for Postiz's public origin
// (OUTREACH_POSTIZ_PUBLIC_URL), hc for Mastodon app registration, st for fleet
// events, and c for timestamps. Publishing is installed only when both dir and
// uiURL are non-empty.
func New(d Docker, dir, uiURL, postizPublicURL string, hc *http.Client, st *fleet.Store, c clock.Clock) *Service {
	if c == nil {
		c = clock.Real{}
	}
	return &Service{
		docker:          d,
		dir:             strings.TrimSpace(dir),
		uiURL:           strings.TrimRight(strings.TrimSpace(uiURL), "/"),
		postizPublicURL: strings.TrimRight(strings.TrimSpace(postizPublicURL), "/"),
		hc:              hc,
		store:           st,
		clock:           c,
		registerTimeout: registerTimeout,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
	}
}

func (s *Service) installed() bool { return s.dir != "" && s.uiURL != "" }

// UIURL returns Postiz's internal interface address when publishing is
// installed, or the empty string otherwise.
func (s *Service) UIURL() string {
	if !s.installed() {
		return ""
	}
	return s.uiURL
}

// State reports whether publishing is installed and running, its containers,
// and whether Mastodon and LinkedIn are set up (never their credentials).
func (s *Service) State(ctx context.Context) (State, error) {
	if !s.installed() {
		return State{}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cts, err := s.publishingContainers(ctx)
	if err != nil {
		return State{}, err
	}
	env, err := readEnv(s.dir)
	if err != nil {
		return State{}, err
	}
	on := false
	for _, ct := range cts {
		if isRunning(ct.State) {
			on = true
			break
		}
	}
	return State{
		Installed:  true,
		On:         on,
		Containers: cts,
		Networks:   env.networkStates(),
	}, nil
}

// On starts every container labelled outreach.group=publishing: data stores
// first, then the workflow engine, then Postiz, and records publishing.started.
func (s *Service) On(ctx context.Context) error {
	if !s.installed() {
		return errors.New("publishing is not installed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cts, err := s.publishingContainers(ctx)
	if err != nil {
		return err
	}
	if len(cts) == 0 {
		return errors.New("turning publishing on: no publishing containers found")
	}
	for _, ct := range cts {
		if err := s.docker.Start(ctx, ct.Name); err != nil {
			return fmt.Errorf("turning publishing on: starting %s: %w", ct.Name, err)
		}
	}
	return s.recordEvent(ctx, "publishing.started", nil)
}

// Off stops every container labelled outreach.group=publishing in reverse
// startup order (Postiz first, then the workflow engine, then data stores),
// and records publishing.stopped.
func (s *Service) Off(ctx context.Context) error {
	if !s.installed() {
		return errors.New("publishing is not installed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cts, err := s.publishingContainers(ctx)
	if err != nil {
		return err
	}
	for i := len(cts) - 1; i >= 0; i-- {
		ct := cts[i]
		if err := s.docker.Stop(ctx, ct.Name); err != nil {
			return fmt.Errorf("turning publishing off: stopping %s: %w", ct.Name, err)
		}
	}
	return s.recordEvent(ctx, "publishing.stopped", nil)
}

// SetNetwork configures Mastodon or LinkedIn in postiz.env, keeping the other
// network's settings untouched. For Mastodon with no ClientID, it registers an
// app on n.Server first. It restarts Postiz when publishing is on, and records
// publishing.network_set with the network's name only.
func (s *Service) SetNetwork(ctx context.Context, n Network) error {
	if !s.installed() {
		return errors.New("publishing is not installed")
	}
	if n.Name != "mastodon" && n.Name != "linkedin" {
		return fmt.Errorf("setting network: unsupported network %q", n.Name)
	}

	var server, clientID, clientSecret string
	switch n.Name {
	case "mastodon":
		var err error
		server, clientID, clientSecret, err = s.prepareMastodon(ctx, n)
		if err != nil {
			return err
		}
	case "linkedin":
		var err error
		clientID, clientSecret, err = validateCredentials("linkedin", n.ClientID, n.ClientSecret)
		if err != nil {
			return err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	env, err := readEnv(s.dir)
	if err != nil {
		return err
	}
	now := s.clock.Now().UTC()
	if n.Name == "mastodon" {
		env.mastodonURL = server
		env.mastodonClientID = clientID
		env.mastodonClientSecret = clientSecret
		env.mastodonSetAt = now
	} else {
		env.linkedinClientID = clientID
		env.linkedinClientSecret = clientSecret
		env.linkedinSetAt = now
	}
	if err := writeEnv(s.dir, env); err != nil {
		return err
	}
	if err := s.restartPostizIfRunning(ctx); err != nil {
		return err
	}
	return s.recordEvent(ctx, "publishing.network_set", map[string]any{"network": n.Name})
}

func (s *Service) prepareMastodon(ctx context.Context, n Network) (server, clientID, clientSecret string, err error) {
	server, err = validateMastodonServer(n.Server)
	if err != nil {
		return "", "", "", err
	}
	hasID := strings.TrimSpace(n.ClientID) != ""
	hasSecret := strings.TrimSpace(n.ClientSecret) != ""
	if hasID != hasSecret {
		return "", "", "", errors.New("setting mastodon: provide both client ID and client secret, or neither to register automatically")
	}
	if hasID {
		clientID, clientSecret, err = validateCredentials("mastodon", n.ClientID, n.ClientSecret)
		return server, clientID, clientSecret, err
	}
	clientID, clientSecret, err = s.registerMastodonApp(ctx, server)
	return server, clientID, clientSecret, err
}

func (s *Service) restartPostizIfRunning(ctx context.Context) error {
	cts, err := s.publishingContainers(ctx)
	if err != nil {
		return err
	}
	for _, ct := range cts {
		if isPostiz(ct) && isRunning(ct.State) {
			if err := s.docker.Restart(ctx, ct.Name); err != nil {
				return fmt.Errorf("restarting %s: %w", ct.Name, err)
			}
			return nil
		}
	}
	return nil
}

func (s *Service) publishingContainers(ctx context.Context) ([]docker.Container, error) {
	all, err := s.docker.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing publishing containers: %w", err)
	}
	var out []docker.Container
	for _, ct := range all {
		if ct.Labels[groupLabel] == publishingGroup {
			out = append(out, ct)
		}
	}
	slices.SortFunc(out, func(a, b docker.Container) int {
		if c := cmp.Compare(stageOf(a), stageOf(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (s *Service) recordEvent(ctx context.Context, kind string, detail map[string]any) error {
	if s.store == nil {
		return nil
	}
	return s.store.RecordEvent(ctx, kind, "", detail)
}

func serviceName(ct docker.Container) string {
	if svc := ct.Labels[composeSvcLabel]; svc != "" {
		return svc
	}
	return strings.TrimPrefix(ct.Name, "outreach-")
}

func stageOf(ct docker.Container) int {
	switch serviceName(ct) {
	case "postiz":
		return stagePostiz
	case "temporal":
		return stageWorkflow
	default:
		return stageStore
	}
}

func isPostiz(ct docker.Container) bool { return stageOf(ct) == stagePostiz }

func isRunning(state string) bool { return state == "running" || state == "restarting" }
