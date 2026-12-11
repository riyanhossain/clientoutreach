package app

import (
	"context"
	"database/sql"
	"net"
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// Options replaces what the application reaches outside the process with,
// so tests run the real application against in-process fakes. The host sets
// only Clock; every other field left empty keeps the real service.
type Options struct {
	Clock              clock.Clock
	Model              llm.Client         // nil: OpenRouter with the key in secrets.env
	Email              *email.Config      // nil: the alias in secrets.env
	OverpassURL        string             // "": the public Overpass instance
	NominatimURL       string             // "": the public Nominatim instance
	OvertureCatalogURL string             // "": overture.CatalogURL
	SiteClient         *http.Client       // nil: sitecheck.NewSafeClient
	Resolver           mailcheck.Resolver // nil: net.DefaultResolver
	Notify             []notify.Option
	// CompanyDomain is the owner's company domain, from config.Config: the
	// guard refuses every send from it. "": none is set.
	CompanyDomain string
	// PublicURL is OUTREACH_PUBLIC_URL, which alert emails link to. "": the
	// app is on a computer.
	PublicURL string
	// Searcher is the install's one web searcher, shared by every agent so
	// its pace holds across them (R9-8). nil: verification runs without
	// search.
	Searcher verify.Searcher
}

func (o Options) verifyOptions() []verify.Option {
	if o.Searcher == nil {
		return nil
	}
	return []verify.Option{verify.WithSearcher(o.Searcher)}
}

func (o Options) osmOptions() []osm.Option {
	var opts []osm.Option
	if o.OverpassURL != "" {
		opts = append(opts, osm.WithOverpassURL(o.OverpassURL))
	}
	if o.NominatimURL != "" {
		opts = append(opts, osm.WithNominatimURL(o.NominatimURL))
	}
	return opts
}

func (o Options) siteClient() *http.Client {
	if o.SiteClient != nil {
		return o.SiteClient
	}
	return sitecheck.NewSafeClient()
}

func (o Options) resolver() mailcheck.Resolver {
	if o.Resolver != nil {
		return o.Resolver
	}
	return net.DefaultResolver
}

// Build constructs the agent on cfg's data directory without running its
// queue: Run runs it, or a test drives it with RunOnce. cfg must carry the
// agent's registry client. Close releases the database.
func Build(ctx context.Context, cfg config.Config, o Options) (*App, error) {
	return build(ctx, cfg, o)
}

// Close closes the agent's database, once Run has returned.
func (a *App) Close() error { return a.db.Close() }

// DB returns the application's database.
func (a *App) DB() *sql.DB { return a.db }

// Jobs returns the job queue, with every handler and schedule registered.
func (a *App) Jobs() *jobs.Queue { return a.jobs }

// Approvals returns the approval queue.
func (a *App) Approvals() *approval.Service { return a.approvals }

// Guard returns the one safety guard every send passes through.
func (a *App) Guard() *safety.Guard { return a.guard }
