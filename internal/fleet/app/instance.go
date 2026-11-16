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

// instanceTimeout bounds one call to an instance.
const instanceTimeout = 5 * time.Second

// Every instance listens on this port inside its container (architecture-fleet §2).
const instancePort = "7878"

func containerName(slot int) string { return fmt.Sprintf("bot-%d", slot) }

func (a *App) readSummary(ctx context.Context, container string) (fleetclient.Summary, error) {
	var s fleetclient.Summary
	err := a.call(ctx, http.MethodGet, container, "/fleet/v1/summary", nil, &s)
	return s, err
}

// waitHealthy asks the instance's /healthz until it answers 200 or
// a.healthWait passes, and then returns the last failure.
func (a *App) waitHealthy(ctx context.Context, container string) error {
	ctx, cancel := context.WithTimeout(ctx, a.healthWait)
	defer cancel()
	ticker := time.NewTicker(a.healthEvery)
	defer ticker.Stop()
	for {
		err := a.call(ctx, http.MethodGet, container, "/healthz", nil, nil)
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

// call sends body as JSON to the instance in container with the fleet's
// token, and decodes the answer into answer when it is not nil. Errors carry
// the URL and status, never the token.
func (a *App) call(ctx context.Context, method, container, path string, body, answer any) error {
	ctx, cancel := context.WithTimeout(ctx, instanceTimeout)
	defer cancel()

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
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", container, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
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
		if ct.Labels["outreach.role"] == "bot" {
			for _, ip := range ct.IPs {
				a.botAddrs[ip] = true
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
	return a.botAddrs[ip]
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
