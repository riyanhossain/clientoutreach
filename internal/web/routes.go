// routes.go is an append-only registry (architecture §3). Each screen adds
// the packages it needs to Deps and its routes to the table, and never
// reorders or removes existing lines, so parallel tasks merge cleanly.

package web

import (
	"database/sql"
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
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
)

// Deps are the packages the dashboard reads from and acts through.
type Deps struct {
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
	Email     channel.Channel // Health only: the dashboard never sends
	Messages  *message.Store
	Container bool   // OUTREACH_CONTAINER=1: ListenAndServe accepts any address
	Version   string // reported by GET /healthz
	// FleetToken is OUTREACH_FLEET_TOKEN: the /fleet/v1/ routes exist only
	// when it is set, and every call must carry it.
	FleetToken string
	BotSlot    int              // OUTREACH_BOT_SLOT, reported in the fleet summary
	Summary    *summary.Service // the fleet summary
	// FleetPublicURL is the fleet's main screen as the owner's browser
	// reaches it, set only in a fleet: the frame then shows the bot's name
	// and an "All bots" link there.
	FleetPublicURL string
	// Secrets is the store the connections screen writes keys and passwords
	// to; it only ever asks whether one is set. SecretsFile is version 1's
	// file, shown as the fallback. Mailbox tests a mailbox before it is saved.
	Secrets     *secrets.Store
	SecretsFile config.Secrets
	Mailbox     *email.Channel
	// Model is the model client. With no key typed, the connections screen
	// tests through its ProbeKept, so a kept key never comes to the dashboard.
	Model llm.Client
	// OwnerKey is OUTREACH_OWNER_KEY: with it, every screen needs the owner's
	// key (architecture-fleet §3); without it, as in version 1, none does.
	OwnerKey string
	// Pool is the bot's mailboxes, which the connections screen adds,
	// removes and resumes. Sequences sends the owner's preflight test.
	Pool      *pool.Service
	Sequences *sequence.Runner
	Strategy  *strategy.Service
	Posts     *posts.Service
	// PostizAPI is OUTREACH_POSTIZ_API, the only address this bot's Postiz key
	// goes to; without it the bot does not publish. Publishers are the bot's
	// networks, one postiz channel each, built only when PostizAPI is set.
	PostizAPI   string
	Publishers  map[string]channel.Publisher
	Signals     *signals.Store
	Browsers    []*browser.Channel
	Fleet       BrowserFleet
	Results     *results.Service    // counts, rates and how sure they are (R7)
	Improve     *improve.Service    // the suggestions register (R7)
	Experiments *experiment.Service // angle experiments (R7)
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.Handle("GET /static/", http.FileServerFS(staticFS))
	mux.HandleFunc("GET /{$}", s.overview)
	mux.HandleFunc("GET /system", s.system)
	mux.HandleFunc("GET /costs", s.costs)
	mux.HandleFunc("POST /pause", s.pause)
	mux.HandleFunc("POST /resume", s.resume)
	mux.HandleFunc("GET /settings", s.sendingPage)
	mux.HandleFunc("POST /settings", s.saveSending)
	mux.HandleFunc("GET /settings/profile", s.profilePage)
	mux.HandleFunc("POST /settings/profile", s.saveProfile)
	mux.HandleFunc("GET /settings/countries", s.countriesPage)
	mux.HandleFunc("POST /settings/countries/{code}", s.saveCountry)
	mux.HandleFunc("GET /leads", s.leadsPage)
	mux.HandleFunc("POST /leads", s.addLead)
	mux.HandleFunc("POST /leads/import", s.importLeads)
	mux.HandleFunc("GET /leads/{id}", s.leadPage)
	mux.HandleFunc("POST /leads/{id}/stage", s.moveLead)
	mux.HandleFunc("GET /campaigns", s.campaignsPage)
	mux.HandleFunc("POST /campaigns", s.createCampaign)
	mux.HandleFunc("GET /campaigns/{id}", s.campaignPage)
	mux.HandleFunc("POST /campaigns/{id}", s.updateCampaign)
	mux.HandleFunc("GET /channels", s.channelsPage)
	mux.HandleFunc("POST /channels/email/test", s.testEmail)
	mux.HandleFunc("POST /channels/{name}/resume", s.resumeChannel)
	mux.HandleFunc("POST /channels/unresolved/{id}/sent", s.resolveSent)
	mux.HandleFunc("POST /channels/unresolved/{id}/not-sent", s.resolveNotSent)
	mux.HandleFunc("GET /approvals", s.approvalsPage)
	mux.HandleFunc("POST /approvals/{id}/approve", s.approveItem)
	mux.HandleFunc("POST /approvals/{id}/reject", s.rejectItem)
	mux.HandleFunc("POST /approvals/{id}/snooze", s.snoozeItem)
	mux.HandleFunc("POST /messages/{id}/edit", s.editMessage)
	mux.HandleFunc("GET /inbox", s.inboxPage)
	mux.HandleFunc("GET /healthz", s.healthz)
	if s.d.FleetToken != "" {
		s.fleetRoutes(mux)
		s.fleetConnectRoutes(mux)
	}
	mux.HandleFunc("GET /settings/connections", s.connectionsPage)
	mux.HandleFunc("POST /settings/connections/model", s.saveModel)
	mux.HandleFunc("POST /settings/connections/model/test", s.testModel)
	mux.HandleFunc("POST /settings/connections/mailboxes", s.saveMailbox)
	mux.HandleFunc("POST /settings/connections/mailboxes/{id}/test", s.testSavedMailbox)
	mux.HandleFunc("POST /settings/connections/mailboxes/{id}/remove", s.removeMailbox)
	mux.HandleFunc("POST /settings/connections/mailboxes/{id}/resume", s.resumeMailbox)
	mux.HandleFunc("POST /settings/connections/server", s.saveMailServer)
	mux.HandleFunc("POST /settings/connections/domains/{domain}/check", s.checkDomain)
	mux.HandleFunc("POST /settings/connections/domains/{domain}/test", s.sendDomainTest)
	mux.HandleFunc("POST /settings/connections/domains/{domain}/arrived", s.confirmDomainTest)
	mux.HandleFunc("GET /brief", s.briefPage)
	mux.HandleFunc("POST /brief", s.saveBrief)
	mux.HandleFunc("GET /strategy", s.strategyPage)
	mux.HandleFunc("GET /strategy/{id}", s.strategyVersionPage)
	mux.HandleFunc("POST /strategy/propose", s.proposeStrategy)
	mux.HandleFunc("POST /strategy/dictate", s.dictateStrategy)
	mux.HandleFunc("POST /strategy/{id}/edit", s.editStrategy)
	mux.HandleFunc("POST /strategy/{id}/approve", s.approveStrategy)
	mux.HandleFunc("POST /strategy/{id}/discard", s.discardStrategy)
	if s.d.PostizAPI != "" {
		mux.HandleFunc("POST /settings/connections/publishing", s.savePublishing)
		mux.HandleFunc("POST /settings/connections/publishing/test", s.testPublishing)
	}
	mux.HandleFunc("GET /posts", s.postsPage)
	mux.HandleFunc("POST /posts/week/{week}/approve", s.approvePostWeek)
	mux.HandleFunc("POST /posts/{id}/edit", s.editPost)
	mux.HandleFunc("POST /posts/{id}/reject", s.rejectPost)
	mux.HandleFunc("POST /posts/{id}/cancel", s.cancelPost)
	mux.HandleFunc("GET /quality", s.qualityPage)
	mux.HandleFunc("GET /experiments", s.experimentsPage)
	mux.HandleFunc("GET /suggestions", s.suggestionsPage)
	mux.HandleFunc("POST /suggestions/{id}/apply", s.applySuggestion)
	mux.HandleFunc("POST /suggestions/{id}/dismiss", s.dismissSuggestion)
}
