package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/browsertest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const (
	linkedInFeedURL          = "https://www.linkedin.com/feed/"
	linkedInSearchURL        = "https://www.linkedin.com/search/results/content/"
	linkedInNotificationsURL = "https://www.linkedin.com/notifications/"
	linkedInMessagingURL     = "https://www.linkedin.com/messaging/"
	viewKeyHeader            = "X-Outreach-View-Key"
	defaultSocialDraftBody   = "Happy to share what helps with site speed and layout at Example Studio."
	navHead                  = `<!doctype html><html><body><header class="global-nav"><ul><li class="global-nav__me"><button>Me</button></li></ul></header><main>`
	linkedInCheckpointHTML   = `<!doctype html><html><body><main><form id="email-pin-challenge" method="post"><input name="pin"></form></main></body></html>`
	linkedInWarningHTML      = `<!doctype html><html><body><main><div class="unusual-activity-notice">Unusual activity detected.</div></main></body></html>`
)

func browserKey(env int) string         { return fmt.Sprintf("fleet-e2e-browser-%d-view-key", env) }
func linkedInPostURL(urn string) string { return "https://www.linkedin.com/feed/update/" + urn + "/" }
func linkedInSearchFor(phrase string) string {
	return linkedInSearchURL + "?" + url.Values{"keywords": {phrase}}.Encode()
}

// browserEngine wraps the R2 Docker engine fake to define browser-1..browser-5
// with their outreach.role=env and outreach.env labels.
type browserEngine struct{ *engine }

func newBrowserEngine() *browserEngine {
	eng := newEngine()
	for env := 1; env <= 5; env++ {
		eng.set(fmt.Sprintf("browser-%d", env), "exited")
	}
	return &browserEngine{engine: eng}
}

func (e *browserEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != "/v1.44/containers/json" {
		e.engine.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, r)
	var rows []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for _, row := range rows {
		if names, _ := row["Names"].([]any); len(names) > 0 {
			name, _ := names[0].(string)
			if env, ok := strings.CutPrefix(strings.TrimPrefix(name, "/"), "browser-"); ok {
				row["Labels"] = map[string]string{"outreach.role": "env", "outreach.env": env}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rows)
}

// browserDialer is a thread-safe browser.Dialer over browsertest pages that
// fails the test if a second operation opens in an environment while one runs.
type browserDialer struct {
	t      *testing.T
	mu     sync.Mutex
	pages  map[string]string
	active map[int]int
	opens  int
	calls  []browsertest.Call
	onOpen func(env int)
}

func newBrowserDialer(t *testing.T) *browserDialer {
	t.Helper()
	return &browserDialer{
		t:      t,
		active: map[int]int{},
		pages: map[string]string{
			linkedInFeedURL:          linkedInFeedHTML(),
			linkedInNotificationsURL: linkedInNotificationsHTML(),
			linkedInMessagingURL:     linkedInMessagingHTML(),
		},
	}
}

func (d *browserDialer) setPage(addr, body string) { d.mu.Lock(); d.pages[addr] = body; d.mu.Unlock() }
func (d *browserDialer) setOnOpen(fn func(int))    { d.mu.Lock(); d.onOpen = fn; d.mu.Unlock() }
func (d *browserDialer) openCount() int            { d.mu.Lock(); defer d.mu.Unlock(); return d.opens }
func (d *browserDialer) recordedCalls() []browsertest.Call {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

func (d *browserDialer) Open(ctx context.Context, env int, hosts []string) (browser.Page, func(), error) {
	d.mu.Lock()
	d.opens++
	d.active[env]++
	if d.active[env] > 1 {
		d.t.Errorf("browser environment %d had %d overlapping operations", env, d.active[env])
	}
	snap := make(map[string]string, len(d.pages))
	for k, v := range d.pages {
		snap[k] = v
	}
	hook := d.onOpen
	d.calls = append(d.calls, browsertest.Call{Op: "Open", Env: env})
	d.mu.Unlock()

	if hook != nil {
		hook(env)
	}
	p, closeInner, err := browsertest.NewDialer(snap).Open(ctx, env, hosts)
	if err != nil {
		d.finish(env)
		return nil, nil, err
	}
	var once sync.Once
	return &e2ePage{d: d, Page: p}, func() { once.Do(func() { closeInner(); d.finish(env) }) }, nil
}

func (d *browserDialer) finish(env int) {
	d.mu.Lock()
	d.active[env]--
	d.calls = append(d.calls, browsertest.Call{Op: "Close", Env: env})
	d.mu.Unlock()
}

func (d *browserDialer) record(c browsertest.Call) {
	d.mu.Lock()
	d.calls = append(d.calls, c)
	d.mu.Unlock()
}

type e2ePage struct {
	d *browserDialer
	browser.Page
}

func (p *e2ePage) Go(ctx context.Context, addr string) error {
	p.d.record(browsertest.Call{Op: "Go", Arg: addr})
	return p.Page.Go(ctx, addr)
}

func (p *e2ePage) Click(ctx context.Context, css string) error {
	p.d.record(browsertest.Call{Op: "Click", Arg: css})
	return p.Page.Click(ctx, css)
}

func (p *e2ePage) Type(ctx context.Context, css, text string) error {
	p.d.record(browsertest.Call{Op: "Type", Arg: css, Text: text})
	return p.Page.Type(ctx, css, text)
}

// browserAPI wraps the fleet's internal API to verify every browser Act and
// Read runs inside its calling bot's currently granted, unreleased lease.
type browserAPI struct {
	t             *testing.T
	next          http.Handler
	mu            sync.Mutex
	activeLeaseID map[int]string
	actsOK        int
	leaseHeld     int
}

func newBrowserAPI(t *testing.T, next http.Handler) *browserAPI {
	t.Helper()
	return &browserAPI{t: t, next: next, activeLeaseID: map[int]string{}}
}

func (a *browserAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/v1/browser/") {
		a.next.ServeHTTP(w, r)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "reading body", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	rec := httptest.NewRecorder()
	a.next.ServeHTTP(rec, r)
	a.observe(r.URL.Path, body, rec.Code, rec.Body.Bytes())
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

func (a *browserAPI) observe(path string, reqBody []byte, code int, respBody []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch path {
	case "/api/v1/browser/lease":
		var l fleetclient.Lease
		var ref fleetclient.Refusal
		if code == http.StatusOK && json.Unmarshal(respBody, &l) == nil {
			a.activeLeaseID[l.Slot] = l.ID
		} else if code == http.StatusConflict && json.Unmarshal(respBody, &ref) == nil && ref.Reason == "lease_held" {
			a.leaseHeld++
		}
	case "/api/v1/browser/release":
		var l fleetclient.Lease
		if code == http.StatusNoContent && json.Unmarshal(reqBody, &l) == nil && a.activeLeaseID[l.Slot] == l.ID {
			delete(a.activeLeaseID, l.Slot)
		}
	case "/api/v1/browser/act":
		var act fleetclient.Act
		if code == http.StatusOK && json.Unmarshal(reqBody, &act) == nil {
			a.actsOK++
			if act.LeaseID == "" || a.activeLeaseID[act.Slot] != act.LeaseID {
				a.t.Errorf("slot %d act used lease %q, active is %q", act.Slot, act.LeaseID, a.activeLeaseID[act.Slot])
			}
		}
	case "/api/v1/browser/read":
		var rd fleetclient.Read
		if code == http.StatusOK && json.Unmarshal(reqBody, &rd) == nil && (rd.LeaseID == "" || a.activeLeaseID[rd.Slot] != rd.LeaseID) {
			a.t.Errorf("slot %d read used lease %q, active is %q", rd.Slot, rd.LeaseID, a.activeLeaseID[rd.Slot])
		}
	}
}

func (a *browserAPI) stats() (actsOK, leaseHeld int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.actsOK, a.leaseHeld
}

// fakeBrowserView plays browser-1's remote view on port 6080.
type fakeBrowserView struct {
	key     string
	mu      sync.Mutex
	headers []http.Header
}

func (v *fakeBrowserView) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	v.headers = append(v.headers, r.Header.Clone())
	v.mu.Unlock()
	if r.Header.Get(viewKeyHeader) != v.key {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "view", Value: v.key, Path: "/"})
	if r.Header.Get("Upgrade") != "websocket" {
		fmt.Fprintf(w, "view %s", r.URL.Path)
		return
	}
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	for brw.Flush() == nil {
		line, err := brw.ReadString('\n')
		if err != nil || line == "close\n" {
			return
		}
		_, _ = brw.WriteString(line)
	}
}

func (v *fakeBrowserView) seenHeaders() []http.Header {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]http.Header(nil), v.headers...)
}

// browserModel answers social draft prompts and forwards everything else to serveModel.
type browserModel struct {
	mu         sync.Mutex
	socialBody string
}

func newBrowserModel() *browserModel           { return &browserModel{socialBody: defaultSocialDraftBody} }
func (m *browserModel) setSocialBody(s string) { m.mu.Lock(); m.socialBody = s; m.mu.Unlock() }

func (m *browserModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error": {"message": "bad request"}}`, http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if r.URL.Path == "/v1/chat/completions" && r.Header.Get("Authorization") == "Bearer "+modelKey &&
		bytes.Contains(raw, []byte(`"example/draft"`)) && bytes.Contains(raw, []byte("quoted_signal")) {
		m.mu.Lock()
		body := m.socialBody
		m.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"body": body, "missing_facts": []string{}})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": string(b)}}},
			"usage":   map[string]any{"prompt_tokens": 40, "completion_tokens": 10, "cost": 0.01},
		})
		return
	}
	serveModel(w, r)
}

type liPost struct {
	urn, handle, author, text string
	at                        time.Time
}

type liReplyCard struct {
	urn, handle, author, postURN, text string
	at                                 time.Time
}

type liThread struct {
	path, handle, author string
	latest               time.Time
	msgs                 []liMsg
}

type liMsg struct {
	urn, body string
	at        time.Time
	fromSelf  bool
}

func linkedInFeedHTML() string { return navHead + `</main></body></html>` }

func linkedInSearchHTML(posts ...liPost) string {
	var b strings.Builder
	b.WriteString(navHead + `<div class="search-results-container"><ul role="list">`)
	for _, p := range posts {
		fmt.Fprintf(&b, `<li><div class="feed-shared-update-v2" data-urn="%s"><div class="update-components-actor"><a class="update-components-actor__meta-link" href="/%s/"><span class="update-components-actor__title">%s</span></a><time datetime="%s">now</time></div><div class="update-components-text"><span dir="ltr">%s</span></div></div></li>`,
			html.EscapeString(p.urn), html.EscapeString(p.handle), html.EscapeString(p.author),
			p.at.UTC().Format(time.RFC3339), html.EscapeString(p.text))
	}
	return b.String() + `</ul></div></main></body></html>`
}

func linkedInPostHTML(p liPost) string {
	return fmt.Sprintf(navHead+`<div class="feed-shared-update-v2" data-urn="%s"><div class="update-components-actor"><a class="update-components-actor__meta-link" href="/%s/"><span class="update-components-actor__title">%s</span></a></div><div class="update-components-text"><span dir="ltr">%s</span></div><div class="comments-comment-box"><div class="ql-editor" contenteditable="true"></div><button class="comments-comment-box__submit-button" type="submit">Comment</button></div></div></main></body></html>`,
		html.EscapeString(p.urn), html.EscapeString(p.handle), html.EscapeString(p.author), html.EscapeString(p.text))
}

func linkedInNotificationsHTML(cards ...liReplyCard) string {
	var b strings.Builder
	b.WriteString(navHead + `<section class="nt-card-list">`)
	for _, c := range cards {
		fmt.Fprintf(&b, `<article class="nt-card nt-card--comment-reply" data-urn="%s"><a class="nt-card__actor" href="/%s/">%s</a><p class="nt-card__text">%s</p><a class="nt-card__post" href="/feed/update/%s/">View</a><time datetime="%s">now</time></article>`,
			html.EscapeString(c.urn), html.EscapeString(c.handle), html.EscapeString(c.author),
			html.EscapeString(c.text), html.EscapeString(c.postURN), c.at.UTC().Format(time.RFC3339))
	}
	return b.String() + `</section></main></body></html>`
}

func linkedInMessagingHTML(threads ...liThread) string {
	var b strings.Builder
	b.WriteString(navHead + `<ul class="msg-conversations-container__conversations-list">`)
	for _, th := range threads {
		fmt.Fprintf(&b, `<li class="msg-conversation-listitem"><a class="msg-conversation-listitem__link" href="%s"><h3>%s</h3><time datetime="%s">now</time></a></li>`,
			html.EscapeString(th.path), html.EscapeString(th.author), th.latest.UTC().Format(time.RFC3339))
	}
	return b.String() + `</ul></main></body></html>`
}

func linkedInThreadHTML(th liThread) string {
	var b strings.Builder
	fmt.Fprintf(&b, navHead+`<div class="msg-thread"><a class="msg-thread__link-to-profile" href="/%s/"><h2 class="msg-entity-lockup__entity-title">%s</h2></a><ul class="msg-s-message-list-content">`,
		html.EscapeString(th.handle), html.EscapeString(th.author))
	for _, m := range th.msgs {
		cls := "msg-s-event-listitem"
		if !m.fromSelf {
			cls += " msg-s-event-listitem--other"
		}
		fmt.Fprintf(&b, `<li><div class="%s" data-event-urn="%s"><time datetime="%s">now</time><p class="msg-s-event-listitem__body">%s</p></div></li>`,
			cls, html.EscapeString(m.urn), m.at.UTC().Format(time.RFC3339), html.EscapeString(m.body))
	}
	return b.String() + `</ul></div></main></body></html>`
}
