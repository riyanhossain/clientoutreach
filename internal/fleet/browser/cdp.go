package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

const (
	goTimeout   = 30 * time.Second
	callTimeout = 10 * time.Second
	// cdpHost is the Host every request names: Chromium's automation
	// endpoint serves only an IP address or localhost (deploy/browser).
	cdpHost = "127.0.0.1:9222"
	// keyHeader carries the browser's view key; the container refuses its
	// automation endpoint to any connection without it (deploy/browser).
	keyHeader = "X-Outreach-View-Key"
	// maxAnswerBytes bounds an HTTP answer from the endpoint; a tab's is
	// well under a kilobyte.
	maxAnswerBytes = 64 << 10
)

// NewDialer returns the Dialer that drives browser-<env> on port 9222 over
// browser-<env>-net with the Chrome DevTools Protocol. hc makes the
// endpoint's HTTP calls; key(env) is browser-<env>'s view key, which every
// request and websocket handshake carries.
func NewDialer(hc *http.Client, key func(env int) string) Dialer {
	return newCDPDialer(hc, func(env int) string { return fmt.Sprintf("browser-%d:9222", env) }, key)
}

// newCDPDialer never follows a redirect: a browser container loads any page,
// so its answers must not send the fleet anywhere else.
func newCDPDialer(hc *http.Client, addr, key func(env int) string) *cdpDialer {
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &cdpDialer{hc: &c, addr: addr, key: key}
}

type cdpDialer struct {
	hc   *http.Client
	addr func(env int) string
	key  func(env int) string
}

func (d *cdpDialer) Open(ctx context.Context, env int, hosts []string) (Page, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	addr, key := d.addr(env), d.key(env)
	var tab struct{ ID string }
	if err := d.endpoint(ctx, http.MethodPut, addr, key, "/json/new?about:blank", &tab); err != nil {
		return nil, nil, fmt.Errorf("browser: opening a tab: %w", err)
	}
	closeTab := func() {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		// Nothing a caller could do about a tab that won't close, and the
		// next operation gets a fresh tab whatever this one left open.
		_ = d.endpoint(ctx, http.MethodGet, addr, key, "/json/close/"+url.PathEscape(tab.ID), nil)
	}
	ws, err := dial(ctx, addr, key, tab.ID)
	if err != nil {
		closeTab()
		return nil, nil, fmt.Errorf("browser: connecting to a tab: %w", err)
	}
	// A page target's id is its main frame's id.
	p := &cdpPage{hosts: hosts, frame: tab.ID, loaded: make(chan struct{}, 1)}
	p.c = newConn(ws, p.event)
	end := func() {
		_ = ws.Close() // the tab closes next, which ends the connection anyway
		closeTab()
	}
	// Only top-level documents are held for the host check; images, scripts
	// and other sub-resources load normally.
	documents := map[string]any{"patterns": []map[string]string{{"urlPattern": "*", "resourceType": "Document", "requestStage": "Request"}}}
	if err := p.c.call(ctx, "Page.enable", nil, nil); err != nil {
		end()
		return nil, nil, err
	}
	if err := p.c.call(ctx, "Fetch.enable", documents, nil); err != nil {
		end()
		return nil, nil, err
	}
	return p, end, nil
}

// endpoint makes one call to the automation endpoint's HTTP interface and
// decodes its JSON answer into out, when out is not nil.
func (d *cdpDialer) endpoint(ctx context.Context, method, addr, key, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+path, nil)
	if err != nil {
		return err
	}
	req.Host = cdpHost
	req.Header.Set(keyHeader, key)
	resp, err := d.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(out)
}

// dial opens the protocol's websocket to the tab id at addr.
func dial(ctx context.Context, addr, key, id string) (*websocket.Conn, error) {
	cfg, err := websocket.NewConfig("ws://"+cdpHost+"/devtools/page/"+url.PathEscape(id), "http://"+cdpHost)
	if err != nil {
		return nil, err
	}
	cfg.Header.Set(keyHeader, key)
	nc, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		if err := nc.SetDeadline(dl); err != nil {
			nc.Close()
			return nil, err
		}
	}
	ws, err := websocket.NewClient(cfg, nc)
	if err != nil {
		nc.Close()
		return nil, err
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		ws.Close()
		return nil, err
	}
	return ws, nil
}

// message is one protocol message: a command's answer (ID) or an event
// (Method).
type message struct {
	ID     int64
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

type request struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

// conn carries commands and their answers over one tab's websocket, and
// hands every event to onEvent on its reading goroutine.
type conn struct {
	ws      *websocket.Conn
	onEvent func(message)
	done    chan struct{} // closed when the connection ends

	mu      sync.Mutex // guards writes, nextID and pending
	nextID  int64
	pending map[int64]chan message
}

func newConn(ws *websocket.Conn, onEvent func(message)) *conn {
	c := &conn{ws: ws, onEvent: onEvent, done: make(chan struct{}), pending: map[int64]chan message{}}
	go c.read()
	return c
}

func (c *conn) read() {
	defer close(c.done)
	for {
		var m message
		if err := websocket.JSON.Receive(c.ws, &m); err != nil {
			return
		}
		if m.Method != "" {
			c.onEvent(m)
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[m.ID]
		delete(c.pending, m.ID)
		c.mu.Unlock()
		if ok {
			ch <- m
		}
	}
}

// send writes a command and returns its id. A non-nil answer channel waits
// for the command's answer.
func (c *conn) send(method string, params any, answer chan message) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	if answer != nil {
		c.pending[c.nextID] = answer
	}
	if err := websocket.JSON.Send(c.ws, request{ID: c.nextID, Method: method, Params: params}); err != nil {
		delete(c.pending, c.nextID)
		return 0, fmt.Errorf("browser: sending %s: %w", method, err)
	}
	return c.nextID, nil
}

// call sends a command, waits for its answer and decodes it into result,
// when result is not nil.
func (c *conn) call(ctx context.Context, method string, params, result any) error {
	answer := make(chan message, 1)
	id, err := c.send(method, params, answer)
	if err != nil {
		return err
	}
	select {
	case m := <-answer:
		if m.Error != nil {
			return fmt.Errorf("browser: %s: %s", method, m.Error.Message)
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(m.Result, result); err != nil {
			return fmt.Errorf("browser: %s: %w", method, err)
		}
		return nil
	case <-c.done:
		return fmt.Errorf("browser: %s: connection closed", method)
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("browser: %s: %w", method, ctx.Err())
	}
}
