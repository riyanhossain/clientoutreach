package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// cdpPage is one tab driven over the Chrome DevTools Protocol.
type cdpPage struct {
	c      *conn
	hosts  []string
	frame  string        // the main frame's id
	loaded chan struct{} // a load event, buffered so the reader never waits

	mu      sync.Mutex // guards url and refused
	url     string
	refused bool // a top-level request was refused since the last Go began
}

// event runs on the connection's reading goroutine, so it never waits for an
// answer.
func (p *cdpPage) event(m message) {
	switch m.Method {
	case "Fetch.requestPaused":
		var e struct {
			RequestID, FrameID string
			Request            struct{ URL string }
		}
		if err := json.Unmarshal(m.Params, &e); err != nil {
			return
		}
		// Every top-level request is checked, redirects included, so no
		// address and no redirect takes the tab off its hosts (R6-11).
		if e.FrameID != p.frame || onHosts(p.hosts, e.Request.URL) {
			_, _ = p.c.send("Fetch.continueRequest", map[string]string{"requestId": e.RequestID}, nil) // a lost write ends the connection, which every call sees
			return
		}
		p.mu.Lock()
		p.refused = true
		p.mu.Unlock()
		_, _ = p.c.send("Fetch.failRequest", map[string]string{"requestId": e.RequestID, "errorReason": "BlockedByClient"}, nil)
	case "Page.frameNavigated":
		var e struct {
			Frame struct{ ID, URL, UnreachableURL string }
		}
		if err := json.Unmarshal(m.Params, &e); err == nil && e.Frame.ID == p.frame {
			if e.Frame.UnreachableURL != "" {
				e.Frame.URL = "" // an error page shows no page
			}
			p.setURL(e.Frame.URL)
		}
	case "Page.navigatedWithinDocument":
		var e struct{ FrameID, URL string }
		if err := json.Unmarshal(m.Params, &e); err == nil && e.FrameID == p.frame {
			p.setURL(e.URL)
		}
	case "Page.loadEventFired":
		select {
		case p.loaded <- struct{}{}:
		default:
		}
	}
}

func (p *cdpPage) setURL(u string) {
	p.mu.Lock()
	p.url = u
	p.mu.Unlock()
}

func (p *cdpPage) URL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.url
}

func (p *cdpPage) Go(ctx context.Context, addr string) error {
	if !onHosts(p.hosts, addr) {
		return ErrHostRefused
	}
	ctx, cancel := context.WithTimeout(ctx, goTimeout)
	defer cancel()
	p.mu.Lock()
	p.refused = false
	p.mu.Unlock()
	select {
	case <-p.loaded:
	default:
	}
	var r struct{ LoaderID, ErrorText string }
	if err := p.c.call(ctx, "Page.navigate", map[string]string{"url": addr}, &r); err != nil {
		return err
	}
	p.mu.Lock()
	refused := p.refused
	p.mu.Unlock()
	switch {
	case refused:
		return ErrHostRefused
	case r.ErrorText != "":
		return fmt.Errorf("browser: loading a page: %s", r.ErrorText)
	case r.LoaderID == "": // the same document: nothing loads
		return nil
	}
	select {
	case <-p.loaded:
		return nil
	case <-p.c.done:
		return errors.New("browser: waiting for a page: connection closed")
	case <-ctx.Done():
		return fmt.Errorf("browser: waiting for a page: %w", ctx.Err())
	}
}

const (
	findJS = `css => Array.from(document.querySelectorAll(css), e => ({
	text: (e.innerText ?? e.textContent ?? "").replace(/\s+/g, " ").trim(),
	attrs: Object.fromEntries(Array.from(e.attributes, a => [a.name, a.value])),
}))`
	centreJS = `css => {
	const e = document.querySelector(css);
	if (!e) return null;
	e.scrollIntoView({block: "center", inline: "center"});
	const r = e.getBoundingClientRect();
	return {x: r.left + r.width / 2, y: r.top + r.height / 2};
}`
	focusJS = `css => {
	const e = document.querySelector(css);
	if (!e) return false;
	e.focus();
	return true;
}`
)

func (p *cdpPage) Find(ctx context.Context, css string) ([]Node, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var nodes []Node
	if err := p.script(ctx, findJS, css, &nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

func (p *cdpPage) Click(ctx context.Context, css string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var at *struct{ X, Y float64 }
	if err := p.script(ctx, centreJS, css, &at); err != nil {
		return err
	}
	if at == nil {
		return ErrNotFound
	}
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		ev := map[string]any{"type": kind, "x": at.X, "y": at.Y, "button": "left", "clickCount": 1}
		if err := p.c.call(ctx, "Input.dispatchMouseEvent", ev, nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *cdpPage) Type(ctx context.Context, css, text string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var focused bool
	if err := p.script(ctx, focusJS, css, &focused); err != nil {
		return err
	}
	if !focused {
		return ErrNotFound
	}
	for _, r := range text {
		key := string(r)
		for _, ev := range []map[string]string{{"type": "keyDown", "key": key, "text": key}, {"type": "keyUp", "key": key}} {
			if err := p.c.call(ctx, "Input.dispatchKeyEvent", ev, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// script calls the JavaScript function fn with the string arg in the page and
// decodes what it returns into out.
func (p *cdpPage) script(ctx context.Context, fn, arg string, out any) error {
	quoted, err := json.Marshal(arg) // a JSON string is a JavaScript string literal
	if err != nil {
		return err
	}
	var r struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct{}
	}
	params := map[string]any{"expression": "(" + fn + ")(" + string(quoted) + ")", "returnByValue": true}
	if err := p.c.call(ctx, "Runtime.evaluate", params, &r); err != nil {
		return err
	}
	if r.ExceptionDetails != nil {
		return errors.New("browser: the page's script failed")
	}
	if err := json.Unmarshal(r.Result.Value, out); err != nil {
		return fmt.Errorf("browser: reading the page: %w", err)
	}
	return nil
}
