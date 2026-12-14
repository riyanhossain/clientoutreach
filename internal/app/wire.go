// wire.go is an append-only registry. Each task adds its own constructor call,
// job handlers and schedules to build, and never reorders or removes existing
// lines, so parallel tasks merge cleanly. The JSON API reads every package,
// so Services stays the last line of build: append new constructors ABOVE it.

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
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
	"github.com/riyanhossain/clientoutreach/internal/scoring"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
	postssource "github.com/riyanhossain/clientoutreach/internal/sources/posts"
	websource "github.com/riyanhossain/clientoutreach/internal/sources/web"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
	"github.com/riyanhossain/clientoutreach/internal/summary"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// App holds every constructed package that serve runs.
type App struct {
	clock  clock.Clock
	db     *sql.DB
	spanID int64 // this run's uptime span, set by start

	log      *actionlog.Log
	settings *settings.Store
	jobs     *jobs.Queue
	llm      llm.Client
	notify   *notify.Notifier
	leads    *leads.Service
	// approvals and guard are kept for Build's callers.
	approvals *approval.Service
	guard     *safety.Guard
	linkedin  *browser.Channel
	services  Services
}

// build opens the database and constructs every package. On error the
// database is closed again.
func build(ctx context.Context, cfg config.Config, o Options) (a *App, err error) {
	if cfg.Registry == nil {
		return nil, errNoRegistry
	}
	c := o.Clock
	file, err := config.LoadSecrets(cfg.SecretsPath)
	if err != nil {
		return nil, err
	}
	sec, err := secrets.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	a = &App{clock: c, db: db}

	a.log = actionlog.New(db, c)
	a.settings = settings.New(db)
	if err := a.settings.SeedCountries(ctx); err != nil {
		return nil, fmt.Errorf("seeding countries: %w", err)
	}
	a.jobs = jobs.New(db, c, a.log)
	// An empty key is allowed: only a model call fails, and none is made
	// until the owner adds the key.
	a.llm = o.Model
	if a.llm == nil {
		a.llm = llm.NewOpenRouter(file.OpenRouterAPIKey, db, a.settings, c, a.log, llm.WithSecrets(sec))
	}
	a.notify = notify.New(db, c, o.Notify...)
	// Version 1's mailbox becomes mailbox 1 before anything can send: the one
	// the email channel is built with, which Options.Email replaces.
	mailboxes := pool.New(db, a.settings, a.log, a.notify, c)
	adoptFrom := file
	if o.Email != nil {
		adoptFrom.EmailAddress, adoptFrom.EmailLogin = o.Email.Address, o.Email.Login
		adoptFrom.IMAPAddr, adoptFrom.SMTPAddr = o.Email.IMAPAddr, o.Email.SMTPAddr
	}
	if err := mailboxes.Adopt(ctx, adoptFrom); err != nil {
		return nil, fmt.Errorf("adopting version 1's mailbox: %w", err)
	}
	osmSource := osm.New(leads.New(db, a.log, c), a.jobs, c, o.osmOptions()...)
	a.leads = leads.New(db, a.log, c)
	fleet := cfg.Registry
	guard := safety.New(db, a.settings, a.log, a.notify, c,
		safety.WithFleet(fleet), safety.WithSignals(signals.New(db, a.log, c)), safety.WithPool(mailboxes),
		safety.WithCompanyDomain(o.CompanyDomain))
	scheduleFleetSync(a.jobs, guard)
	verifier := verify.New(db, o.siteClient(), a.llm, a.leads, a.log, c, o.verifyOptions()...)
	campaigns := campaign.New(db, a.settings, a.leads, guard, a.log, c,
		campaign.WithRecipientCheck(mailcheck.New(o.resolver())), campaign.WithOwnerVerdicts(verifier))

	a.jobs.Register("system.heartbeat", a.heartbeat)
	a.jobs.Register("source.osm.fetch", osmSource.HandleFetch)
	a.jobs.Register("sitecheck.run", sitecheck.NewHandler(db, sitecheck.New(o.siteClient()), a.leads, a.jobs, a.log, c))
	a.jobs.Register("lead.score", scoring.New(db, a.llm, a.leads, a.settings, a.jobs).HandleScore)
	a.jobs.Register("campaign.source", campaigns.HandleSource)
	a.jobs.Register("campaign.enroll", campaigns.HandleEnroll)

	a.jobs.Schedule("system.heartbeat", "system.heartbeat", time.Minute)
	a.jobs.Schedule("campaign.source", "campaign.source", 24*time.Hour)
	a.jobs.Schedule("campaign.enroll", "campaign.enroll", time.Hour)
	approvals := approval.New(db, a.settings, a.log, c)
	messages := message.New(db, c)
	drafts := drafting.New(db, a.llm, a.settings, campaigns, a.leads, messages, approvals, a.notify, a.log, c)
	a.jobs.Register("draft.sequence", drafts.HandleSequence)
	// The channel asks the inbox which threads are the bot's before reading
	// the owner's sent mail, and the inbox reads mail through the channel,
	// so the inbox is set after the channel is built.
	var inboxService *inbox.Service
	linkedin, inboxOpts, sequenceOpts := linkedIn(fleet)
	emailConfig := email.Config{Address: file.EmailAddress, Login: file.EmailLogin,
		AppPassword: file.EmailAppPassword, IMAPAddr: file.IMAPAddr, SMTPAddr: file.SMTPAddr}
	if o.Email != nil {
		emailConfig = *o.Email
	}
	emailConfig.Clock = c
	emailConfig.Settings, emailConfig.Secrets = a.settings, sec
	emailConfig.Pool = mailboxes
	emailConfig.IsBotThread = func(ctx context.Context, ids []string) bool { return inboxService.IsBotThread(ctx, ids) }
	emailConfig.OnUnreadable = unreadableAlert(a.notify, mailboxes)
	emailConfig.OnSentCopyFailed = sentCopyAlert(a.notify, mailboxes)
	emailChannel := email.New(emailConfig)
	inboxService = inbox.New(db, emailChannel, mailboxes, messages, a.leads, campaigns, guard, approvals, a.llm,
		a.settings, a.notify, a.jobs, a.log, c, inboxOpts...)
	a.jobs.Register("inbox.poll", inboxService.HandlePoll)
	a.jobs.Register("inbox.classify", inboxService.HandleClassify)
	a.jobs.Register("inbox.followup", inboxService.HandleFollowUp)
	a.jobs.Schedule("inbox.poll", "inbox.poll", 5*time.Minute)
	sequences := sequence.New(db, a.settings, messages, campaigns, a.leads, guard, emailChannel, a.jobs, a.notify,
		a.log, c, inboxService, mailboxes, sequenceOpts...)
	a.jobs.Register("sequence.tick", sequences.HandleTick)
	a.jobs.Register("message.send", sequences.HandleSend)
	a.jobs.Schedule("sequence.tick", "sequence.tick", 5*time.Minute)

	a.approvals, a.guard = approvals, guard
	fleetSummary := summary.New(db, a.settings, guard, c, file, sec)
	mailChecker := mailcheck.New(o.resolver())
	a.jobs.Register("mailbox.preflight", mailboxes.HandlePreflight(mailChecker))
	a.jobs.Register("mailserver.check", mailboxes.HandleServerCheck(mailChecker))
	a.jobs.Schedule("mailserver.check", "mailserver.check", 24*time.Hour)
	gatherer := evidence.NewGatherer(db, sitecheck.New(o.siteClient()), a.llm, a.leads, a.jobs, a.log, c)
	a.jobs.Register("lead.evidence", gatherer.HandleGather)
	// No web search in R4 (CO-069): strategy stays without WithWebSearch.
	strategies := strategy.New(db, a.settings, a.llm, campaigns, osmSource, a.jobs, a.log, c)
	a.jobs.Register("strategy.write", strategies.HandleWrite)
	a.jobs.Register("strategy.apply", strategies.HandleApply)
	webSource := websource.New(a.leads, sitecheck.New(o.siteClient()), a.llm, a.jobs, a.log, c)
	a.jobs.Register("source.web.read", webSource.HandleRead)
	overtureReader := overture.NewReader(&http.Client{Timeout: 2 * time.Minute}, o.OvertureCatalogURL)
	a.jobs.Register("source.overture.fetch", overture.New(overtureReader, a.leads, a.jobs, c).HandleFetch)
	postStore := posts.New(db, a.settings, a.log, c)
	// Each network publishes through this bot's own Postiz workspace (R5-6).
	var publishers map[string]channel.Publisher
	if cfg.PostizAPI != "" {
		postizClient := &http.Client{Timeout: time.Minute}
		publishers = map[string]channel.Publisher{}
		for _, n := range settings.SocialNetworks() {
			publishers[n] = postiz.New(cfg.PostizAPI, sec, n, postizClient, c)
		}
		postRunner := posts.NewRunner(postStore, guard, publishers, a.settings, a.log, c)
		a.jobs.Register("posts.tick", func(ctx context.Context, _ json.RawMessage) error { return postRunner.Tick(ctx) })
		a.jobs.Schedule("posts.tick", "posts.tick", 5*time.Minute)
	}
	postPlanner := posts.NewPlanner(postStore, a.llm, a.settings, a.notify, a.log, c)
	a.jobs.Register("posts.plan", func(ctx context.Context, _ json.RawMessage) error { return postPlanner.Plan(ctx) })
	a.jobs.Schedule("posts.plan", "posts.plan", 24*time.Hour)
	if len(publishers) > 0 {
		postChecker := posts.NewChecker(postStore, guard, publishers, a.settings, a.notify, c)
		a.jobs.Register("posts.check", func(ctx context.Context, _ json.RawMessage) error { return postChecker.Check(ctx) })
		a.jobs.Schedule("posts.check", "posts.check", 15*time.Minute)
	}
	a.linkedin = linkedin
	postsSource := postssource.New(a.leads, signals.New(db, a.log, c), campaigns, a.jobs, a.log, c, linkedin)
	a.jobs.Register("source.posts.search", postsSource.HandleSearch)
	a.jobs.Register("inbox.browser", inboxService.HandleBrowserPoll)
	a.jobs.Schedule("inbox.browser", "inbox.browser", 30*time.Minute)
	socialDrafts := drafting.NewSocial(db, a.llm, a.settings, signals.New(db, a.log, c), a.leads, campaigns, messages, approvals, a.log, c)
	a.jobs.Register("draft.social", socialDrafts.HandleSocial)
	a.jobs.Schedule("draft.social", "draft.social", 15*time.Minute)
	signalStore := signals.New(db, a.log, c)
	browserChannels := []*browser.Channel{linkedin}
	improvements := improve.New(db, campaigns, results.New(db, a.settings, c), strategies, a.llm, a.settings, a.log, c)
	experiments := experiment.New(db, results.New(db, a.settings, c), a.log, c)
	a.jobs.Register("experiment.watch", experiments.HandleWatch)
	a.jobs.Schedule("experiment.watch", "experiment.watch", time.Hour)
	a.jobs.Register("improve.weekly", improvements.HandleWeekly(experiments))
	a.jobs.Schedule("improve.weekly", "improve.weekly", 24*time.Hour)
	a.jobs.OnDead(func(ctx context.Context, kind string, _ int64) {
		err := a.notify.Alert(ctx, notify.KindNeedsReview, "Job "+kind+" stopped",
			"It failed on every try and will not run again on its own. Its last error is on the System screen.", 0)
		if err != nil {
			slog.ErrorContext(ctx, "raising the alert for a dead job", "kind", kind, "err", err)
		}
	})
	a.jobs.Schedule("jobs.prune", "jobs.prune", 24*time.Hour)
	a.jobs.Register("system.backup", backupHandler(db, cfg.DataDir))
	a.jobs.Schedule("system.backup", "system.backup", 24*time.Hour)
	a.jobs.Register("alerts.email", func(ctx context.Context, _ json.RawMessage) error {
		_, err := sequences.EmailAlerts(ctx, o.PublicURL)
		return err
	})
	a.jobs.Schedule("alerts.email", "alerts.email", 15*time.Minute)
	a.jobs.Register("lead.verify", verifier.HandleVerify)
	a.services = Services{DB: db, Settings: a.settings, Log: a.log, Jobs: a.jobs, Clock: c,
		Leads: a.leads, Guard: guard, Approvals: approvals, Notifier: a.notify, Campaigns: campaigns,
		OSM: osmSource, Email: emailChannel, Messages: messages, Version: cfg.Version, Summary: fleetSummary,
		Secrets: sec, Mailbox: emailChannel, Model: a.llm, Pool: mailboxes, Sequences: sequences,
		Strategy: strategies, Posts: postStore, PostizAPI: cfg.PostizAPI, Publishers: publishers,
		Signals: signalStore, Browsers: browserChannels, Fleet: fleet,
		Results: results.New(db, a.settings, c), Improve: improvements, Experiments: experiments,
		Inbox: inboxService, MailCheck: mailChecker, CompanyDomain: o.CompanyDomain,
		Verify: verifier}
	return a, nil
}

// unreadableAlert raises one needs_review alert naming the mailbox a message
// was skipped in because it could not be read; while it is unread, later
// skips in that mailbox raise no other.
func unreadableAlert(n *notify.Notifier, mailboxes *pool.Service) func(context.Context, int64) {
	return func(ctx context.Context, id int64) {
		name := fmt.Sprintf("mailbox %d", id)
		if m, err := mailboxes.Get(ctx, id); err == nil {
			name = m.Address
		}
		err := n.Alert(ctx, notify.KindNeedsReview, "A message in "+name+" could not be read",
			"Outreach skipped it and read the rest of the mail. Open it in your mail program to see what it says.", 0)
		if err != nil {
			slog.ErrorContext(ctx, "raising the alert for an unreadable message", "mailbox", id, "err", err)
		}
	}
}

// sentCopyAlert raises a needs_review alert naming the mailbox whose sent
// message could not be saved to its Sent folder, at most one a day for each
// mailbox. It holds no recipient, subject or text.
func sentCopyAlert(n *notify.Notifier, mailboxes *pool.Service) func(context.Context, int64) {
	return func(ctx context.Context, id int64) {
		name := fmt.Sprintf("mailbox %d", id)
		if m, err := mailboxes.Get(ctx, id); err == nil {
			name = m.Address
		}
		err := n.AlertDaily(ctx, notify.KindNeedsReview, "Sent mail from "+name+" could not be saved to its Sent folder",
			"The email itself went out; only its copy is missing. Look at this mailbox's Sent folder on its mail server.")
		if err != nil {
			slog.ErrorContext(ctx, "raising the alert for a Sent copy that failed", "mailbox", id, "err", err)
		}
	}
}
