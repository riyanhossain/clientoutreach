package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

const (
	botOneIP         = "172.21.0.3"
	postizUIHost     = "postiz:5000"
	publisherHostURL = "http://localhost:7809"
)

// botIPDocker wraps the R2 Docker engine fake so bot-1 carries a container IP
// on bot-1-net, exercising the real docker.Client.List -> IsBotAddr path.
type botIPDocker struct {
	*engine
	ips map[string]string
}

func (d *botIPDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != "/v1.44/containers/json" {
		d.engine.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	d.engine.ServeHTTP(rec, r)
	var rows []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for _, row := range rows {
		names, _ := row["Names"].([]any)
		if len(names) == 0 {
			continue
		}
		name, _ := names[0].(string)
		if ip := d.ips[strings.TrimPrefix(name, "/")]; ip != "" {
			row["NetworkSettings"] = map[string]any{
				"Networks": map[string]any{"bot-net": map[string]string{"IPAddress": ip}},
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rows)
}

type seenPostizReq struct {
	Method, Path, Host string
	Cookies            []string
}

// fakePostizUI stands in for Postiz's web interface behind port 7809.
type fakePostizUI struct {
	mu   sync.Mutex
	reqs []seenPostizReq
}

func (f *fakePostizUI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, seenPostizReq{
		Method:  r.Method,
		Path:    r.URL.RequestURI(),
		Host:    r.Host,
		Cookies: append([]string(nil), r.Header.Values("Cookie")...),
	})
	f.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "auth", Value: "postiz-session", Path: "/"})
	// Attempt to overwrite the owner cookie; the fleet proxy must drop it.
	http.SetCookie(w, &http.Cookie{Name: web.OwnerCookie, Value: "forged-by-postiz", Path: "/"})
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("postiz-ui-ok"))
}

func (f *fakePostizUI) seen() []seenPostizReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seenPostizReq(nil), f.reqs...)
}

type publisherFleetHarness struct {
	t      *testing.T
	clock  *clock.Fake
	screen http.Handler
	postiz *fakePostizUI
}

// fakeBotOneHandler answers /healthz and /fleet/v1/summary immediately so
// Prepare does not wait 60s for a running bot-1 to come up.
func fakeBotOneHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/healthz" {
		_, _ = w.Write([]byte(`{"ok":true}`))
		return
	}
	_, _ = w.Write([]byte(`{}`))
}

func newPublisherFleetHarness(t *testing.T) *publisherFleetHarness {
	t.Helper()
	clk := clock.NewFake(start)
	eng := newEngine()
	eng.set("bot-1", "running")
	dockerSrv := httptest.NewServer(&botIPDocker{engine: eng, ips: map[string]string{"bot-1": botOneIP}})
	t.Cleanup(dockerSrv.Close)
	botOneSrv := httptest.NewServer(http.HandlerFunc(fakeBotOneHandler))
	t.Cleanup(botOneSrv.Close)

	postizUI := &fakePostizUI{}
	postizSrv := httptest.NewServer(postizUI)
	t.Cleanup(postizSrv.Close)

	net := &network{engine: eng, addrs: map[string]string{
		dockerHost:   dockerSrv.Listener.Addr().String(),
		"bot-1:7878": botOneSrv.Listener.Addr().String(),
		postizUIHost: postizSrv.Listener.Addr().String(),
	}}
	var tokens [5]string
	keys := fleetweb.Keys{Fleet: fleetKey}
	for i := range tokens {
		tokens[i], keys.Bots[i] = botToken(i+1), botKey(i+1)
	}
	cfg := fleetapp.Config{
		Addr: "127.0.0.1:7878", APIAddr: "127.0.0.1:7870", DataDir: t.TempDir(),
		Tokens: tokens, DockerHost: "tcp://" + dockerHost,
		PostizUI: "http://" + postizUIHost, PublishingDir: t.TempDir(),
	}
	a, err := fleetapp.New(t.Context(), cfg, clk, net.client())
	if err != nil {
		t.Fatalf("building fleet app: %v", err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("closing fleet app: %v", err)
		}
	})
	if err := a.Prepare(t.Context()); err != nil {
		t.Fatalf("fleet Prepare: %v", err)
	}
	return &publisherFleetHarness{
		t: t, clock: clk, screen: fleetweb.New(a, clk, keys, net.client().Transport), postiz: postizUI,
	}
}

func (f *publisherFleetHarness) send(method, rawURL, remoteAddr string, headers http.Header) (*http.Response, string) {
	f.t.Helper()
	req := httptest.NewRequestWithContext(f.t.Context(), method, rawURL, nil)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	for k, vs := range headers {
		req.Header[k] = append([]string(nil), vs...)
	}
	rec := httptest.NewRecorder()
	f.screen.ServeHTTP(rec, req)
	resp := rec.Result()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		f.t.Fatalf("reading %s %s: %v", method, rawURL, err)
	}
	return resp, string(body)
}

func (f *publisherFleetHarness) mintHandoff() string {
	f.t.Helper()
	h := http.Header{
		"Origin": {"http://127.0.0.1:7878"},
		"Cookie": {web.OwnerCookie + "=" + fleetKey},
	}
	resp, body := f.send(http.MethodPost, "http://127.0.0.1:7878/publishing/open", "", h)
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if resp.StatusCode != http.StatusSeeOther || err != nil || u.Host != "localhost:7809" ||
		u.Path != "/owner-handoff" || u.Query().Get("t") == "" || strings.Contains(loc, fleetKey) {
		f.t.Fatalf("POST /publishing/open = %s, Location %q, body %q; want 303 to localhost:7809/owner-handoff", resp.Status, loc, body)
	}
	return loc
}

func TestPublisherPortKeepsTheOwnerKey(t *testing.T) {
	f := newPublisherFleetHarness(t)
	ownerCookie := http.Header{"Cookie": {web.OwnerCookie + "=" + fleetKey}}

	assertPublisherHostAndKeyGate(t, f, ownerCookie)
	cookie := assertPublisherHandoff(t, f)

	// Owner cookie opens 7809, never reaches Postiz UI, and Postiz cannot overwrite it.
	proxyHeaders := http.Header{"Cookie": {cookie.Name + "=" + cookie.Value + "; auth=postiz-session"}}
	okResp, okBody := f.send(http.MethodGet, publisherHostURL+"/launches", "", proxyHeaders)
	if okResp.StatusCode != http.StatusOK || okBody != "postiz-ui-ok" {
		t.Fatalf("authenticated GET 7809 = %s, %q; want 200 postiz-ui-ok", okResp.Status, okBody)
	}
	seen := f.postiz.seen()
	if len(seen) != 1 || seen[0].Host != "localhost:7809" || strings.Join(seen[0].Cookies, ";") != "auth=postiz-session" {
		t.Fatalf("Postiz UI saw %+v, want Host localhost:7809 and only Postiz's auth cookie", seen)
	}
	for _, c := range okResp.Cookies() {
		if c.Name == web.OwnerCookie {
			t.Errorf("fleet let Postiz set %s cookie", web.OwnerCookie)
		}
	}

	assertBotAddrRefusedOnPublisher(t, f, ownerCookie)
	if len(f.postiz.seen()) != 1 {
		t.Errorf("Postiz UI saw %d requests after bot attempts, want still 1", len(f.postiz.seen()))
	}
}

func assertPublisherHostAndKeyGate(t *testing.T, f *publisherFleetHarness, ownerCookie http.Header) {
	t.Helper()
	// Host-per-port: 7809 refuses 127.0.0.1; 7878 and bot ports refuse localhost.
	for _, raw := range []string{"http://127.0.0.1:7809/", "http://localhost:7878/", "http://localhost:7801/"} {
		if resp, _ := f.send(http.MethodGet, raw, "", ownerCookie); resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s answered %s, want 403", raw, resp.Status)
		}
	}
	// Port 7809 opens only with the fleet's owner key (never none, bot key, or wrong key).
	for name, cookie := range map[string]string{
		"no key":    "",
		"bot key":   web.OwnerCookie + "=" + botKey(1),
		"wrong key": web.OwnerCookie + "=wrong-key",
	} {
		h := http.Header{}
		if cookie != "" {
			h.Set("Cookie", cookie)
		}
		if resp, _ := f.send(http.MethodGet, publisherHostURL+"/launches", "", h); resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET 7809 with %s answered %s, want 403", name, resp.Status)
		}
	}
	if got := f.postiz.seen(); len(got) != 0 {
		t.Fatalf("Postiz UI received %+v before any valid owner request", got)
	}
}

func assertPublisherHandoff(t *testing.T, f *publisherFleetHarness) *http.Cookie {
	t.Helper()
	handoffURL := f.mintHandoff()
	resp, page := f.send(http.MethodGet, handoffURL, "", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Location") != "" || !strings.Contains(page, `href="/"`) {
		t.Fatalf("GET handoff = %s, Location %q, body %q; want 200 continue page without redirect", resp.Status, resp.Header.Get("Location"), page)
	}
	cs := resp.Cookies()
	if len(cs) != 1 || cs[0].Name != web.OwnerCookie || cs[0].Value != fleetKey ||
		!cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode || cs[0].Path != "/" {
		t.Fatalf("handoff set cookies %+v, want HttpOnly SameSite=Strict owner cookie", cs)
	}
	// Token works once only, and another token expires after 60s.
	if again, _ := f.send(http.MethodGet, handoffURL, "", nil); again.StatusCode != http.StatusForbidden || len(again.Cookies()) != 0 {
		t.Errorf("reusing handoff token = %s, cookies %v; want 403 and no cookie", again.Status, again.Cookies())
	}
	lateURL := f.mintHandoff()
	f.clock.Advance(60 * time.Second)
	if late, _ := f.send(http.MethodGet, lateURL, "", nil); late.StatusCode != http.StatusForbidden || len(late.Cookies()) != 0 {
		t.Errorf("expired handoff token = %s, cookies %v; want 403 and no cookie", late.Status, late.Cookies())
	}
	return cs[0]
}

func assertBotAddrRefusedOnPublisher(t *testing.T, f *publisherFleetHarness, ownerCookie http.Header) {
	t.Helper()
	botTokenURL := f.mintHandoff()
	botChecks := []struct {
		rawURL string
		hdr    http.Header
	}{
		{publisherHostURL + "/launches", ownerCookie},
		{botTokenURL, nil},
		{publisherHostURL + "/integrations/social/mastodon?code=c&state=s", http.Header{"Sec-Fetch-Site": {"cross-site"}}},
	}
	for _, bc := range botChecks {
		if resp, _ := f.send(http.MethodGet, bc.rawURL, botOneIP+":41234", bc.hdr); resp.StatusCode != http.StatusForbidden {
			t.Errorf("bot request to %s answered %s, want 403", bc.rawURL, resp.Status)
		}
	}
}
