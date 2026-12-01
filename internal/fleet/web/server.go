// Package web serves the fleet's screens on the main screen's address
// (architecture-fleet §11): every bot at a glance, one bot, a new bot, the
// first run, the controls, everything waiting on the owner, and the
// containers' resources, publishing, and the publisher's own screens on its
// port. Every route sits behind the instance's one gate, web.Gate.
package web

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

//go:embed templates
var templateFS embed.FS

// App is the fleet service as the screens use it; *fleetapp.App is the one
// the product passes.
type App interface {
	Snapshot(ctx context.Context) ([]fleetapp.Slot, error)
	Samples(ctx context.Context, container string, since time.Time) ([]fleet.Sample, error)
	CreateBot(ctx context.Context, name string, goal fleetclient.Goal, brief, hint string,
		identity settings.OwnerProfile, budgetMicros int64, countries []string) (fleet.Bot, error)
	StartBot(ctx context.Context, slot int) error
	StopBot(ctx context.Context, slot int) error
	PauseBot(ctx context.Context, slot int) error
	ResumeBot(ctx context.Context, slot int) error
	PauseAll(ctx context.Context) error
	ResumeAll(ctx context.Context) error
	IsBotAddr(ip netip.Addr) bool
	IsBrowserAddr(ip netip.Addr) bool
	ConnectModel(ctx context.Context, slot int, c fleetapp.ModelConnection) (fleetapp.ConnectResult, error)
	ConnectMailbox(ctx context.Context, slot int, c fleetapp.MailboxConnection) (fleetapp.ConnectResult, error)
	Publisher() *publish.Service
	Environments(ctx context.Context) ([]fleetapp.EnvironmentState, error)
	CreateEnvironment(ctx context.Context, name string) (fleet.Environment, error)
	ArchiveEnvironment(ctx context.Context, env int) error
	UseEnvironment(ctx context.Context, botSlot, env int) error
	AddAccount(ctx context.Context, env int, network string, termsAccepted bool) error
	CheckSignIn(ctx context.Context, env int, network string) (bool, error)
	GoLive(ctx context.Context, env int, network string) error
	OpenView(ctx context.Context, env int) (release func(), err error)
	Networks() []string
}

type server struct {
	app   App
	clock clock.Clock

	views [maxEnvironments]http.Handler // each browser's view, by environment slot

	mu       sync.Mutex
	handoffs map[string]time.Time // one-time tokens to the publisher's host, by expiry
}

// New returns the fleet's screens over app, each bot's dashboard on that
// bot's port and the publisher's screens on its port, all behind web.Gate
// with the fleet's key except the publisher's network sign-in return and its
// owner handoff (architecture-fleet §15.6, R5-7), and each port on its own
// host. It reaches the bots, the publisher and the browsers' views through rt
// (nil is http.DefaultTransport). The stylesheet and fonts are the
// instance's own embedded files.
func New(app App, c clock.Clock, keys Keys, rt http.RoundTripper) http.Handler {
	s := &server{app: app, clock: c, handoffs: map[string]time.Time{}}
	for i := range s.views {
		s.views[i] = browserView(i+1, keys.Browsers[i], rt)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", dashboard.Static())
	mux.HandleFunc("GET /{$}", s.fleetPage)
	mux.HandleFunc("GET /bots/new", s.newBotPage)
	mux.HandleFunc("POST /bots", s.createBot)
	mux.HandleFunc("GET /bots/{slot}", s.botPage)
	mux.HandleFunc("POST /bots/{slot}/environment", s.useEnvironment)
	mux.HandleFunc("POST /bots/{slot}/{action}", s.control)
	mux.HandleFunc("POST /pause-all", s.pauseAll)
	mux.HandleFunc("POST /resume-all", s.resumeAll)
	mux.HandleFunc("GET /needs-you", s.needsYouPage)
	mux.HandleFunc("GET /environments", s.environmentsPage)
	mux.HandleFunc("POST /environments", s.createEnvironment)
	mux.HandleFunc("GET /environments/{slot}", s.environmentPage)
	mux.HandleFunc("POST /environments/{slot}/archive", s.archiveEnvironment)
	mux.HandleFunc("POST /environments/{slot}/accounts", s.addAccount)
	mux.HandleFunc("POST /environments/{slot}/accounts/{network}/check", s.checkSignIn)
	mux.HandleFunc("POST /environments/{slot}/accounts/{network}/live", s.goLive)
	mux.HandleFunc("GET /environments/{slot}/view", s.viewPage)
	mux.HandleFunc("GET /environments/{slot}/view/{path...}", s.passView)
	mux.HandleFunc("GET /resources", s.resourcesPage)
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /welcome", s.welcomePage)
	mux.HandleFunc("POST /welcome/{step}", s.welcomeStep)
	mux.HandleFunc("GET /publishing", s.publishingPage)
	mux.HandleFunc("POST /publishing/on", s.publishingOn)
	mux.HandleFunc("POST /publishing/off", s.publishingOff)
	mux.HandleFunc("POST /publishing/open", s.openPublisher)
	mux.HandleFunc("POST /publishing/networks/{network}", s.setNetwork)
	var bots [maxBots]http.Handler
	for i := range bots {
		bots[i] = botDashboard(i+1, keys.Bots[i], rt)
	}
	gated := dashboard.Gate(keys.Fleet, byPort(byPublisherPort(app, rt, mux), bots))
	return refuseBots(app, hostPerPort(signInReturn(s.ownerHandoff(keys.Fleet, gated))))
}

// refuseBots answers 403 to a request from a bot or browser container's
// address, on every port. The fleet shares a network with every bot and
// browser, which can forge the Host and Origin headers web.Gate reads
// (architecture-fleet §3, §16.2). A source that cannot be read is refused too.
func refuseBots(app App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		src, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			http.Error(w, "Forbidden: containers cannot use the fleet's screens.", http.StatusForbidden)
			return
		}
		ip := src.Addr().Unmap()
		if app.IsBotAddr(ip) || app.IsBrowserAddr(ip) {
			http.Error(w, "Forbidden: containers cannot use the fleet's screens.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// healthz answers the image's HEALTHCHECK, which asks the main screen.
func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintln(w, `{"ok":true}`)
}

// frame is what the fleet's base template draws around every screen.
type frame struct {
	Current        string // "fleet", "needs", "resources", "publishing", "new" or the bot's path
	Bots           []botRow
	Used, Max      int
	Running, Needs int
	Notice         string
	Content        any
}

// page is one request's view of the fleet: every bot's row, every active
// environment, and the time in the owner's timezone.
type page struct {
	rows []botRow
	envs []fleetapp.EnvironmentState
	now  time.Time
}

func (s *server) load(ctx context.Context) (page, error) {
	slots, err := s.app.Snapshot(ctx)
	if err != nil {
		return page{}, err
	}
	envs, err := s.app.Environments(ctx)
	if err != nil {
		return page{}, err
	}
	now := s.clock.Now()
	rows := make([]botRow, 0, len(slots))
	for _, sl := range slots {
		rows = append(rows, rowOf(sl, now))
	}
	return page{rows: rows, envs: envs, now: now}, nil
}

// render writes templates/<name>.html inside the fleet's frame.
func (s *server) render(w http.ResponseWriter, r *http.Request, p page, current, name string, content any) {
	s.renderStatus(w, r, http.StatusOK, p, current, name, content)
}

// renderStatus writes templates/<name>.html with HTTP status code.
func (s *server) renderStatus(w http.ResponseWriter, r *http.Request, code int, p page, current, name string, content any) {
	f := frame{Current: current, Bots: p.rows, Used: len(p.rows), Max: maxBots, Notice: noticeOf(r, p.rows), Content: content}
	for _, row := range p.rows {
		f.Needs += row.Needs
		if row.State == "Running" {
			f.Running++
		}
	}
	f.Needs += stoppedUsedAccounts(p.envs)
	var dst http.ResponseWriter = w
	if code != http.StatusOK {
		dst = &statusWriter{ResponseWriter: w, code: code}
	}
	if err := dashboard.Render(dst, r, templateFS, f, "templates/base.html", "templates/"+name+".html"); err != nil {
		s.fail(w, r, err)
	}
}

type statusWriter struct {
	http.ResponseWriter
	code int
	sent bool
}

func (w *statusWriter) WriteHeader(int) {}

func (w *statusWriter) Write(p []byte) (int, error) {
	if !w.sent {
		w.sent = true
		w.ResponseWriter.WriteHeader(w.code)
	}
	return w.ResponseWriter.Write(p)
}

// fail logs err once, at the boundary, and answers 500.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "fleet screen request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "Something went wrong. The details are in the log.", http.StatusInternalServerError)
}
