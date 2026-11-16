// Package docker is a small client for the Docker Engine API, reached through
// the docker-proxy: it lists, reads stats of, starts, stops and restarts only
// containers that carry an outreach.role label (architecture-fleet §3,
// invariant 12).
package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// apiPrefix pins the Engine API version. 1.44 (Docker 25) is the lowest
// version every current engine still accepts, and an unversioned path is
// deprecated.
const apiPrefix = "/v1.44"

// roleLabel marks a container the fleet may read and control.
const roleLabel = "outreach.role"

// Container is one labelled container.
type Container struct {
	Name, State string
	Labels      map[string]string
	StartedAt   time.Time
	IPs         []netip.Addr // its address on each network, sorted; none while stopped
}

// Client talks to one Docker Engine.
type Client struct {
	base    string
	hc      *http.Client
	hostErr error

	mu     sync.Mutex
	listed map[string]bool // names the last List returned
}

// New returns a client for host, a DOCKER_HOST value: tcp://host:port, or
// unix:///path/to/docker.sock for a local run. A unix host gets a copy of hc
// that dials the socket.
func New(host string, hc *http.Client) *Client {
	c := &Client{hc: hc}
	switch {
	case strings.HasPrefix(host, "tcp://"):
		c.base = "http://" + strings.TrimPrefix(host, "tcp://")
	case strings.HasPrefix(host, "unix://"):
		sock := strings.TrimPrefix(host, "unix://")
		unix := *hc
		unix.Transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		}
		c.hc = &unix
		c.base = "http://docker"
	default:
		c.hostErr = fmt.Errorf("unsupported DOCKER_HOST %q: want tcp:// or unix://", host)
	}
	return c
}

// List returns the containers, running or not, that carry an outreach.role
// label, and remembers their names: Start, Stop and Restart act only on a name
// the latest List returned.
func (c *Client) List(ctx context.Context) ([]Container, error) {
	var summaries []struct {
		Names           []string
		State           string
		Labels          map[string]string
		NetworkSettings struct {
			Networks map[string]struct{ IPAddress string }
		}
	}
	q := url.Values{"all": {"1"}, "filters": {`{"label":["` + roleLabel + `"]}`}}
	if err := c.get(ctx, "/containers/json?"+q.Encode(), &summaries); err != nil {
		return nil, fmt.Errorf("listing containers: %w", err)
	}
	var out []Container
	listed := map[string]bool{}
	for _, s := range summaries {
		if _, ok := s.Labels[roleLabel]; !ok || len(s.Names) == 0 {
			continue
		}
		ct := Container{Name: strings.TrimPrefix(s.Names[0], "/"), State: s.State, Labels: s.Labels}
		for _, n := range s.NetworkSettings.Networks {
			if ip, err := netip.ParseAddr(n.IPAddress); err == nil {
				ct.IPs = append(ct.IPs, ip)
			}
		}
		slices.SortFunc(ct.IPs, netip.Addr.Compare)
		var inspect struct{ State struct{ StartedAt time.Time } }
		if err := c.get(ctx, "/containers/"+url.PathEscape(ct.Name)+"/json", &inspect); err != nil {
			return nil, fmt.Errorf("inspecting %s: %w", ct.Name, err)
		}
		ct.StartedAt = inspect.State.StartedAt
		out = append(out, ct)
		listed[ct.Name] = true
	}
	c.mu.Lock()
	c.listed = listed
	c.mu.Unlock()
	return out, nil
}

// Start starts a listed container. Starting a running one is not an error.
func (c *Client) Start(ctx context.Context, name string) error {
	return c.control(ctx, name, "start")
}

// Stop stops a listed container. Stopping a stopped one is not an error.
func (c *Client) Stop(ctx context.Context, name string) error {
	return c.control(ctx, name, "stop")
}

// Restart restarts a listed container.
func (c *Client) Restart(ctx context.Context, name string) error {
	return c.control(ctx, name, "restart")
}

func (c *Client) control(ctx context.Context, name, action string) error {
	c.mu.Lock()
	ok := c.listed[name]
	c.mu.Unlock()
	if !ok {
		return fmt.Errorf("refusing to %s %q: not a listed outreach container", action, name)
	}
	resp, err := c.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(name)+"/"+action)
	if err != nil {
		return fmt.Errorf("%s %s: %w", action, name, err)
	}
	defer resp.Body.Close()
	// 304 means the container is already in the asked-for state.
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if err := checkStatus(resp); err != nil {
		return fmt.Errorf("%s %s: %w", action, name, err)
	}
	return nil
}

// get sends a GET for path and decodes the JSON answer into v.
func (c *Client) get(ctx context.Context, path string, v any) error {
	resp, err := c.do(ctx, http.MethodGet, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("decoding the engine's answer: %w", err)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string) (*http.Response, error) {
	if c.hostErr != nil {
		return nil, c.hostErr
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+apiPrefix+path, nil)
	if err != nil {
		return nil, err
	}
	return c.hc.Do(req)
}

// checkStatus turns a non-2xx answer into an error carrying the engine's
// message.
func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	var body struct{ Message string }
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return fmt.Errorf("engine answered %d", resp.StatusCode)
	}
	if json.Unmarshal(b, &body) != nil || body.Message == "" {
		body.Message = strings.TrimSpace(string(b))
	}
	return fmt.Errorf("engine answered %d: %s", resp.StatusCode, body.Message)
}
