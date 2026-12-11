package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

// setupLinkLine finds the setup link in a log line.
var setupLinkLine = regexp.MustCompile(`setup_link="http://127\.0\.0\.1:7878/setup\?code=([A-Za-z0-9_-]+)"`)

// serveConfig is a computer's service on a temporary data directory. The
// Docker proxy is a closed loopback port, so the browsers' start steps fail
// at once and nothing leaves the machine.
func serveConfig(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	dir := t.TempDir()
	return config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"), Addr: "127.0.0.1:0"}
}

// service is runService on a loopback port. err is set before done is closed.
type service struct {
	url    string
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// startService runs the service on cfg and returns once it answers /healthz.
func startService(t *testing.T, cfg config.Config) *service {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	s := &service{url: "http://" + ln.Addr().String(), cancel: cancel, done: make(chan struct{})}
	go func() {
		s.err = runService(ctx, cfg, "", ln)
		close(s.done)
	}()
	t.Cleanup(func() {
		cancel()
		<-s.done
	})
	deadline := time.After(10 * time.Second)
	for {
		if resp, err := s.do(t, http.MethodGet, "/healthz", nil, nil); err == nil && resp.StatusCode == http.StatusOK {
			return s
		}
		select {
		case <-s.done:
			t.Fatalf("the service stopped before it answered: %v", s.err)
		case <-deadline:
			t.Fatal("the service did not answer /healthz within 10 s")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// stop shuts the service down and returns what runService returned.
func (s *service) stop(t *testing.T) error {
	t.Helper()
	s.cancel()
	select {
	case <-s.done:
		return s.err
	case <-time.After(10 * time.Second):
		t.Fatal("the service did not stop within 10 s")
		return nil
	}
}

// do sends a request from the app's own page, with cookie if it is set.
func (s *service) do(t *testing.T, method, path string, body any, cookie *http.Cookie) (*http.Response, error) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.url+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://127.0.0.1:7878")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err == nil {
		resp.Body.Close()
	}
	return resp, err
}

// createOwner creates the owner account with the setup code and returns the
// new session's cookie.
func (s *service) createOwner(t *testing.T, code string) *http.Cookie {
	t.Helper()
	resp, err := s.do(t, http.MethodPost, "/api/auth/setup",
		map[string]string{"code": code, "email": "owner@example.com", "password": "correct horse battery"}, nil)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("creating the owner: %v, %v", resp, err)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "outreach_session" {
			return c
		}
	}
	t.Fatal("the setup answered without a session cookie")
	return nil
}

func TestServeLogsSetupLinkUntilOwnerExists(t *testing.T) {
	logs := captureLogs(t)
	cfg := serveConfig(t)
	s := startService(t, cfg)

	m := setupLinkLine.FindStringSubmatch(logs.String())
	if m == nil {
		t.Fatalf("the log holds no setup link:\n%s", logs)
	}
	// The logged link is the one that creates the owner.
	s.createOwner(t, m[1])
	if err := s.stop(t); err != nil {
		t.Fatalf("runService returned %v, want nil", err)
	}

	logs.Reset()
	if err := startService(t, cfg).stop(t); err != nil {
		t.Fatalf("runService returned %v, want nil", err)
	}
	if strings.Contains(logs.String(), "setup?code=") {
		t.Errorf("the log holds a setup link once the owner exists:\n%s", logs)
	}
}

func TestServeAnswersApiOnlyThroughGate(t *testing.T) {
	logs := captureLogs(t)
	s := startService(t, serveConfig(t))
	m := setupLinkLine.FindStringSubmatch(logs.String())
	if m == nil {
		t.Fatalf("the log holds no setup link:\n%s", logs)
	}

	status := func(path string, cookie *http.Cookie) int {
		t.Helper()
		resp, err := s.do(t, http.MethodGet, path, nil, cookie)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		return resp.StatusCode
	}
	for _, path := range []string{"/api/auth/check", "/api/agents", "/api/agents/ag_7k2m9x4qpz3c/leads"} {
		if got := status(path, nil); got != http.StatusUnauthorized {
			t.Errorf("GET %s signed out = %d, want 401", path, got)
		}
	}
	if got := status("/", nil); got == http.StatusUnauthorized {
		t.Error("the app's page is behind the gate")
	}

	session := s.createOwner(t, m[1])
	if got := status("/api/auth/check", session); got != http.StatusNoContent {
		t.Errorf("GET /api/auth/check signed in = %d, want 204", got)
	}
	// Past the gate, the API answers.
	if got := status("/api/agents", session); got != http.StatusOK {
		t.Errorf("GET /api/agents signed in = %d, want 200", got)
	}
}

// captureLogs sends the default logger to a buffer until the test ends.
func captureLogs(t *testing.T) *syncBuffer {
	t.Helper()
	var buf syncBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// syncBuffer is a buffer goroutines may log to at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

// decode sends a request as do does and decodes the JSON answer into v.
func (s *service) decode(t *testing.T, method, path string, body any, cookie *http.Cookie, v any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.url+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://127.0.0.1:7878")
	req.AddCookie(cookie)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("%s %s = %d, not JSON: %v", method, path, resp.StatusCode, err)
	}
}

func TestServeHandsTheCompanyDomainToEveryAgent(t *testing.T) {
	logs := captureLogs(t)
	cfg := serveConfig(t)
	cfg.CompanyDomain = "company.example"
	s := startService(t, cfg)
	m := setupLinkLine.FindStringSubmatch(logs.String())
	if m == nil {
		t.Fatalf("the log holds no setup link:\n%s", logs)
	}
	session := s.createOwner(t, m[1])

	for _, name := range []string{"Clinics, Austin", "Clinics, Leeds"} {
		var agent struct{ ID string }
		s.decode(t, http.MethodPost, "/api/agents", map[string]string{"name": name, "goal": "book_calls"}, session, &agent)
		var v struct {
			CompanyDomain string `json:"company_domain"`
		}
		s.decode(t, http.MethodGet, "/api/agents/"+agent.ID+"/connections", nil, session, &v)
		if v.CompanyDomain != "company.example" {
			t.Errorf("agent %q: company_domain = %q, want the service's", name, v.CompanyDomain)
		}
	}
}
