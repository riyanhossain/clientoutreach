// Package browser holds the tests for the browser image's automation relay,
// automation_auth.py (architecture-fleet §16.2).
package browser

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

const (
	viewKey   = "relay-test-key"
	keyHeader = "X-Outreach-View-Key"
	// cdpHost is the Host the fleet names; the relay must pass it unchanged
	// so that Chromium's own Host check still applies.
	cdpHost = "127.0.0.1:9222"
)

// upstream stands in for Chromium's automation endpoint: it counts the
// connections that reach it and records each request it is sent.
type upstream struct {
	srv *httptest.Server

	mu    sync.Mutex
	conns int
	seen  []*http.Request
}

func newUpstream(t *testing.T) *upstream {
	t.Helper()
	u := &upstream{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /json/version", func(w http.ResponseWriter, r *http.Request) {
		u.record(r)
		fmt.Fprint(w, `{"Browser":"Chrome"}`)
	})
	mux.Handle("/devtools/page/{id}", websocket.Server{
		Handshake: func(_ *websocket.Config, r *http.Request) error { u.record(r); return nil },
		Handler:   func(ws *websocket.Conn) { _, _ = io.Copy(ws, ws) },
	})
	u.srv = httptest.NewUnstartedServer(mux)
	u.srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			u.mu.Lock()
			u.conns++
			u.mu.Unlock()
		}
	}
	u.srv.Start()
	t.Cleanup(u.srv.Close)
	return u
}

func (u *upstream) record(r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.seen = append(u.seen, r.Clone(r.Context()))
}

// startRelay runs automation_auth.py in front of up and returns the address
// it listens on.
func startRelay(t *testing.T, up *upstream) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed; CI runs this test")
	}
	_, upPort, err := net.SplitHostPort(up.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(python, "automation_auth.py", "0", upPort, "127.0.0.1")
	cmd.Env = []string{"OUTREACH_VIEW_KEY=" + viewKey}
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	// The relay prints the port it listens on once it is listening.
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the relay did not start: %v", err)
	}
	f := strings.Fields(line)
	return net.JoinHostPort("127.0.0.1", f[len(f)-1])
}

func dialRelay(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	// A relay that holds a connection open fails the test instead of hanging it.
	if err := c.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return c
}

func versionRequest(keys ...string) *http.Request {
	req, _ := http.NewRequest(http.MethodGet, "http://"+cdpHost+"/json/version", nil)
	for _, k := range keys {
		req.Header.Add(keyHeader, k)
	}
	return req
}

func upgradeRequest(keys ...string) *http.Request {
	req := versionRequest(keys...)
	req.URL.Path = "/devtools/page/TAB1"
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Sec-WebSocket-Version", "13")
	return req
}

func TestAutomationPortRefusesWithoutKey(t *testing.T) {
	up := newUpstream(t)
	relay := startRelay(t, up)
	for _, keys := range [][]string{nil, {"wrong-key"}, {viewKey + "x"}, {viewKey, viewKey}, {viewKey, "wrong-key"}} {
		for _, req := range []*http.Request{versionRequest(keys...), upgradeRequest(keys...)} {
			c := dialRelay(t, relay)
			if err := req.Write(c); err != nil {
				t.Fatal(err)
			}
			r := bufio.NewReader(c)
			resp, err := http.ReadResponse(r, req)
			if err != nil {
				t.Fatalf("%s with keys %q: %v", req.URL.Path, keys, err)
			}
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s with keys %q: status %d, want 403", req.URL.Path, keys, resp.StatusCode)
			}
			if _, err := r.ReadByte(); err != io.EOF {
				t.Errorf("%s with keys %q: after the 403 the connection gave %v, want it closed", req.URL.Path, keys, err)
			}
		}
	}
	up.mu.Lock()
	defer up.mu.Unlock()
	if up.conns != 0 {
		t.Errorf("%d connections reached the upstream, want none", up.conns)
	}
}

func TestAutomationPortRelaysWithKey(t *testing.T) {
	up := newUpstream(t)
	relay := startRelay(t, up)

	c := dialRelay(t, relay)
	req := versionRequest(viewKey)
	if err := req.Write(c); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != `{"Browser":"Chrome"}` {
		t.Errorf("/json/version: status %d, body %q", resp.StatusCode, body)
	}

	cfg, err := websocket.NewConfig("ws://"+cdpHost+"/devtools/page/TAB1", "http://"+cdpHost)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Header.Set(keyHeader, viewKey)
	ws, err := websocket.NewClient(cfg, dialRelay(t, relay))
	if err != nil {
		t.Fatalf("websocket through the relay: %v", err)
	}
	if err := websocket.Message.Send(ws, "ping"); err != nil {
		t.Fatal(err)
	}
	var echo string
	if err := websocket.Message.Receive(ws, &echo); err != nil || echo != "ping" {
		t.Errorf("websocket echo = %q, %v", echo, err)
	}

	up.mu.Lock()
	defer up.mu.Unlock()
	if len(up.seen) != 2 {
		t.Fatalf("the upstream saw %d requests, want 2", len(up.seen))
	}
	for _, r := range up.seen {
		if v := r.Header.Values(keyHeader); len(v) != 0 {
			t.Errorf("%s reached the upstream with the key header", r.URL.Path)
		}
		if r.Host != cdpHost {
			t.Errorf("%s reached the upstream with Host %q, want %q", r.URL.Path, r.Host, cdpHost)
		}
	}
	if o := up.seen[1].Header.Get("Origin"); o != "http://"+cdpHost {
		t.Errorf("the websocket reached the upstream with Origin %q, want it unchanged", o)
	}
}
