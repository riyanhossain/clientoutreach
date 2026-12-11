package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// webApp is the service on a fresh install: the host over an empty registry
// and the owner's browser on api.New, with no owner account and no agent
// yet. The embedded harness drives the agent use points it at; every agent
// the host builds gets the harness's fakes.
type webApp struct {
	*harness
	root *testing.T
	reg  *fleet.Store
	dir  string   // the service's data directory
	code string   // the setup link's code
	ids  []string // the agents created, stopped when the test ends
}

func newWebApp(t *testing.T, bs ...business) *webApp {
	t.Helper()
	h := &harness{t: t, ctx: t.Context(), clock: clock.NewFake(start), mail: emailtest.NewServers(t),
		places: &places{list: bs}, models: newModels()}
	mapData := httptest.NewServer(h.places)
	t.Cleanup(mapData.Close)
	site := httptest.NewServer(http.HandlerFunc(h.places.serveSite))
	t.Cleanup(site.Close)
	mailConfig := h.mail.Config
	h.opts = app.Options{Clock: h.clock, Model: h.models, Email: &mailConfig, OverpassURL: mapData.URL,
		NominatimURL: mapData.URL, SiteClient: siteClient(site), Resolver: fakeDNS{},
		Notify: []notify.Option{notify.WithRunner(noDesktop)}}

	w := &webApp{harness: h, root: t, dir: t.TempDir()}
	reg, err := fleet.Open(h.ctx, filepath.Join(w.dir, "outreach.db"), h.clock)
	h.check(err, "opening the registry")
	closeOnCleanup(t, "the registry", reg.Close)
	w.reg = reg
	local := fleetclient.LocalDeps{Registry: reg, Browsers: fleetapp.New(fleetapp.Config{}, reg, h.clock, &http.Client{})}
	h.host = host.New(host.Config{DataDir: w.dir}, reg,
		host.Deps{Local: local, Options: func(string) app.Options { return h.opts }}, h.clock)
	// Registered after the registry's close, so it runs before it.
	t.Cleanup(func() {
		for _, id := range w.ids {
			if err := h.host.Stop(context.WithoutCancel(h.ctx), id); err != nil {
				t.Errorf("stopping agent %s: %v", id, err)
			}
		}
	})

	// The real clock, as signIn explains.
	a, err := auth.Open(h.ctx, filepath.Join(w.dir, "auth.db"), clock.Real{}, auth.Config{})
	h.check(err, "opening the sign-in store")
	closeOnCleanup(t, "the sign-in store", a.Close)
	link, ok, err := a.SetupLink(h.ctx)
	if err != nil || !ok {
		t.Fatalf("making the setup link = %v, %v", ok, err)
	}
	u, err := url.Parse(link)
	h.check(err, "reading the setup link")
	w.code = u.Query().Get("code")
	h.owner = &owner{t: t, auth: a}
	h.owner.serve(h.host, reg, h.clock)
	return w
}

// step runs f as the sub-test name, with the harness failing that sub-test,
// and ends the test when it fails, since every step builds on the last.
func (w *webApp) step(name string, f func(t *testing.T)) {
	w.root.Helper()
	ok := w.root.Run(name, func(t *testing.T) {
		w.t, w.owner.t = t, t
		defer func() { w.t, w.owner.t = w.root, w.root }()
		f(t)
	})
	if !ok {
		w.root.FailNow()
	}
}

// use points the harness at the running agent id and readies it to send as
// newHarness readies its agent: the owner profile and working hours, and the
// email channel turned on through Test connection.
func (w *webApp) use(id string) {
	w.t.Helper()
	a, ok := w.host.Agent(id)
	if !ok {
		w.t.Fatalf("agent %s is not running", id)
	}
	w.id, w.app = id, a
	// Registered after the agents' stop, so it runs before it.
	w.root.Cleanup(w.requireNoFailedJobs)
	st := w.settings()
	w.check(st.SetProfile(w.ctx, profile), "setting the owner profile")
	w.check(st.Set(w.ctx, "working_hours", workingHours), "setting working hours")
	w.turnOnEmail()
}

// expect sends a request from a page of the app and fails the test unless
// it answers want. It decodes the answer into out unless out is nil.
func (o *owner) expect(method, path string, in, out any, want int) {
	o.t.Helper()
	rec := o.send(method, path, in)
	if rec.Code != want {
		o.t.Fatalf("%s %s answered %d, want %d:\n%s", method, path, rec.Code, want, rec.Body)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			o.t.Fatalf("decoding the answer to %s %s: %v\n%s", method, path, err, rec.Body)
		}
	}
}

// signedIn is the service as the owner's browser reaches it: every request
// carries the session cookie.
func (o *owner) signedIn() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(o.cookie)
		o.handler.ServeHTTP(w, r)
	})
}
