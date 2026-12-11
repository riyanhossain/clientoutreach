package app

import (
	"database/sql"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
	"github.com/riyanhossain/clientoutreach/internal/summary"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// Services are one agent's services that the JSON API's screens use.
type Services struct {
	DB       *sql.DB
	Settings *settings.Store
	Log      *actionlog.Log
	Jobs     *jobs.Queue
	Clock    clock.Clock

	Leads     *leads.Service
	Guard     *safety.Guard
	Approvals *approval.Service
	Notifier  *notify.Notifier
	Campaigns *campaign.Service
	OSM       *osm.Source
	Email     channel.Channel // Health only: the screens never send
	Messages  *message.Store
	Inbox     *inbox.Service
	Version   string
	Summary   *summary.Service
	// Secrets only ever answers whether a key or password is set (R8-5).
	Secrets *secrets.Store
	Mailbox *email.Channel
	Model   llm.Client
	Pool    *pool.Service
	// Sequences sends the owner's preflight test.
	Sequences *sequence.Runner
	Strategy  *strategy.Service
	Posts     *posts.Service
	// PostizAPI is the only address this agent's Postiz key goes to;
	// Publishers are its networks, set only with PostizAPI.
	PostizAPI   string
	Publishers  map[string]channel.Publisher
	Signals     *signals.Store
	Browsers    []*browser.Channel
	Fleet       fleetclient.Client // the agent's registry client
	Results     *results.Service
	Improve     *improve.Service
	Experiments *experiment.Service
	// MailCheck reads a mailbox domain's SPF and DMARC records.
	MailCheck *mailcheck.Checker
	// CompanyDomain is shown on Connections, read-only; "" when none is set.
	CompanyDomain string
	// Verify gives each lead's verdict and takes the owner's own.
	Verify *verify.Service
}

// Services returns the agent's services for the JSON API.
func (a *App) Services() Services { return a.services }
