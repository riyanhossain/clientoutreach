package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// instanceTimeout bounds one call to an instance. connectTimeout bounds a
// connection call instead: a real model or mailbox test can take several
// seconds per model.
const (
	instanceTimeout = 5 * time.Second
	connectTimeout  = 60 * time.Second
)

// Every instance listens on this port inside its container (architecture-fleet §2).
const instancePort = "7878"

func containerName(slot int) string { return fmt.Sprintf("bot-%d", slot) }

func (a *App) readSummary(ctx context.Context, slot int) (fleetclient.Summary, error) {
	var s fleetclient.Summary
	err := a.call(ctx, http.MethodGet, slot, "/fleet/v1/summary", nil, &s)
	return s, err
}

// waitHealthy asks the instance of the bot in slot for /healthz until it
// answers 200 or a.healthWait passes, and then returns the last failure.
func (a *App) waitHealthy(ctx context.Context, slot int) error {
	ctx, cancel := context.WithTimeout(ctx, a.healthWait)
	defer cancel()
	ticker := time.NewTicker(a.healthEvery)
	defer ticker.Stop()
	for {
		err := a.call(ctx, http.MethodGet, slot, "/healthz", nil, nil)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-ticker.C:
		}
	}
}

// call sends body as JSON to the instance of the bot in slot with that bot's
// own token, and decodes the answer into answer when it is not nil. A
// connection call may take a.connectTimeout, and the bot's 400 with
// {ok, detail} is its answer too: its refusal of the details, in the owner's
// words. Errors carry the URL and status, never the token or the body.
func (a *App) call(ctx context.Context, method string, slot int, path string, body, answer any) error {
	connection := strings.HasPrefix(path, "/fleet/v1/connections/")
	timeout := a.instanceTimeout
	if connection {
		timeout = a.connectTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	container := containerName(slot)
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("%s %s: encoding the request: %w", container, path, err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+container+":"+instancePort+path, r)
	if err != nil {
		return fmt.Errorf("%s %s: %w", container, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+a.cfg.Tokens[slot-1])
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", container, path, err)
	}
	defer resp.Body.Close()
	refused := connection && resp.StatusCode == http.StatusBadRequest
	if resp.StatusCode/100 != 2 && !refused {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s %s answered %s: %s", container, path, resp.Status, strings.TrimSpace(string(msg)))
	}
	if answer == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(answer); err != nil {
		return fmt.Errorf("%s %s: reading the answer: %w", container, path, err)
	}
	return nil
}

func (a *App) listContainers(ctx context.Context) error {
	cts, err := a.docker.List(ctx)
	if err != nil {
		return err
	}
	states := make(map[string]string, len(cts))
	for _, ct := range cts {
		states[ct.Name] = ct.State
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.containers = states
	for _, ct := range cts {
		switch ct.Labels["outreach.role"] {
		case "bot":
			for _, ip := range ct.IPs {
				a.botAddrs[ip.Unmap()] = true
			}
		case "env":
			for _, ip := range ct.IPs {
				a.browserAddrs[ip.Unmap()] = true
			}
		}
	}
	return nil
}

// IsBotAddr reports whether ip has belonged to a bot container in any
// listing since the fleet started. The main screen refuses such requests:
// bots share networks with the fleet and could otherwise drive its screens
// with a forged Host and Origin. Addresses are never forgotten, so a bot
// restarted between listings is refused at once; only bot-N and the fleet
// hold addresses on bot-N-net, and published-port traffic arrives from the
// network's gateway, so a remembered address never belongs to the owner.
func (a *App) IsBotAddr(ip netip.Addr) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.botAddrs[ip.Unmap()]
}

// IsBrowserAddr reports whether ip has belonged to a browser environment
// container (outreach.role=env) in any listing since the fleet started. Both
// the main screen and the internal API refuse such requests: browsers load
// untrusted pages and share a network with the fleet, so they must never
// reach the fleet's screens or internal API (architecture-fleet §16.2).
// Addresses are never forgotten, so a browser restarted between listings is
// refused at once.
func (a *App) IsBrowserAddr(ip netip.Addr) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.browserAddrs[ip.Unmap()]
}

func (a *App) containerState(name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.containers[name]
}

func (a *App) setContainerState(name, state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.containers[name] = state
}
