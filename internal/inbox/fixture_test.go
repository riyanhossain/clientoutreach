package inbox_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// t0 is Monday 16 November 2026 at 10:00 UTC.
var t0 = time.Date(2026, time.November, 16, 10, 0, 0, 0, time.UTC)

var profile = settings.OwnerProfile{
	Name:            "Example Owner",
	BusinessName:    "Example Studio",
	BusinessAddress: "1 Example Street, Austin, TX",
	BookingURL:      "https://book.example.com/call",
	Services:        []string{"Websites", "Mobile apps"},
}

// env is an inbox over a fresh database and a pool of fake mailboxes, with
// the packages around it.
type env struct {
	db        *sql.DB
	clock     *clock.Fake
	srv       *emailtest.Servers
	secrets   *secrets.Store
	model     *llmtest.Fake
	log       *actionlog.Log
	settings  *settings.Store
	leads     *leads.Service
	messages  *message.Store
	guard     *safety.Guard
	pool      *pool.Service
	approvals *approval.Service
	inbox     *inbox.Service
}

// newEnv returns an env whose clock starts at t0, with the email channel
// turned on, the owner profile filled in, a pool holding mailbox 1
// (outreach@example.com, the fake servers' first mailbox), and a model that
// answers with replies in order.
func newEnv(t *testing.T, replies ...string) *env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	l := actionlog.New(db, c)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, l, n, c)
	ld := leads.New(db, l, c)
	ms := message.New(db, c)
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	e := &env{db: db, clock: c, srv: emailtest.NewServers(t), secrets: sec, model: llmtest.NewFake(replies...),
		log: l, settings: st, leads: ld, messages: ms, guard: g, pool: pool.New(db, st, l, n, c),
		approvals: approval.New(db, st, l, c)}

	cfg := e.srv.Config
	cfg.Clock, cfg.Pool, cfg.Secrets = c, e.pool, sec
	cfg.IsBotThread = func(ctx context.Context, ids []string) bool { return e.inbox.IsBotThread(ctx, ids) }
	e.inbox = inbox.New(db, email.New(cfg), e.pool, ms, ld, campaign.New(db, st, ld, g, l, c), g,
		e.approvals, e.model, st, n, jobs.New(db, c, l), l, c)
	if id := e.addPoolMailbox(t, e.srv.Config); id != 1 {
		t.Fatalf("first mailbox has id %d, want 1", id)
	}

	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	if err := g.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("turning the email channel on: %v", err)
	}
	if err := st.SetProfile(t.Context(), profile); err != nil {
		t.Fatalf("setting the owner profile: %v", err)
	}
	return e
}

// addMailbox adds address, signing in as itself, to the fake servers and to
// the pool, with its password in the secrets store, and returns its id.
func (e *env) addMailbox(t *testing.T, address string) int64 {
	t.Helper()
	cfg := e.srv.AddMailbox(address, address, "emailtest-password-"+address)
	if err := e.secrets.Set(secrets.Name("mailbox:"+address), cfg.AppPassword); err != nil {
		t.Fatalf("keeping the password of %s: %v", address, err)
	}
	return e.addPoolMailbox(t, cfg)
}

func (e *env) addPoolMailbox(t *testing.T, cfg email.Config) int64 {
	t.Helper()
	id, err := e.pool.Add(t.Context(), pool.Mailbox{Way: "other", Address: cfg.Address, Login: cfg.Login,
		IMAPAddr: cfg.IMAPAddr, SMTPAddr: cfg.SMTPAddr})
	if err != nil {
		t.Fatalf("adding mailbox %s: %v", cfg.Address, err)
	}
	return id
}

// seeded is a contacted lead in an active enrolment: step 1 was sent from
// mailbox 1 as <name>.1@outreach.example.com and step 2 is scheduled.
type seeded struct {
	lead, enrollment, step1, step2 int64
	address                        string
}

func emailOf(name string) string { return "info@" + name + ".example.com" }

func firstID(name string) string { return name + ".1@outreach.example.com" }

// contacted stores a business lead called name with website
// https://<name>.example.com and address info@<name>.example.com, as
// seeded describes.
func (e *env) contacted(t *testing.T, name string) seeded {
	t.Helper()
	return e.contactedAt(t, name, "https://"+name+".example.com", emailOf(name))
}

func (e *env) contactedAt(t *testing.T, name, website, address string) seeded {
	t.Helper()
	return e.contactedFrom(t, 1, name, website, address)
}

// contactedFrom is contactedAt with the enrolment on mailbox mailboxID.
func (e *env) contactedFrom(t *testing.T, mailboxID int64, name, website, address string) seeded {
	t.Helper()
	ctx := t.Context()
	lead, _, err := e.leads.Upsert(ctx, leads.NewLead{Kind: "business", Name: name, Website: website, Country: "US",
		Segment: "A", Source: "manual", SourceRef: name,
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: address, Published: true}}})
	if err != nil {
		t.Fatalf("storing lead %s: %v", name, err)
	}
	if err := e.leads.SetStage(ctx, lead.ID, leads.StageContacted, "first_contact"); err != nil {
		t.Fatalf("contacting lead %s: %v", name, err)
	}
	en := e.enroll(t, lead.ID, name)
	step1 := e.insert(t, message.Message{LeadID: lead.ID, EnrollmentID: en, MailboxID: mailboxID, Channel: "email",
		Direction: message.DirectionOut, StepNo: 1, To: address, From: "outreach@example.com", Subject: "Quick idea",
		Body: "Step one.", Status: message.StatusSent, SentAt: t0.Add(-48 * time.Hour), ExternalID: firstID(name)})
	step2 := e.insert(t, message.Message{LeadID: lead.ID, EnrollmentID: en, MailboxID: mailboxID, Channel: "email",
		Direction: message.DirectionOut, StepNo: 2, To: address, From: "outreach@example.com", Subject: "Re: Quick idea",
		Body: "Step two.", Status: message.StatusScheduled, ScheduledAt: t0.Add(48 * time.Hour)})
	return seeded{lead: lead.ID, enrollment: en, step1: step1, step2: step2, address: address}
}

// enroll puts leadID in a new active campaign and makes the enrolment active,
// as approving its sequence would.
func (e *env) enroll(t *testing.T, leadID int64, name string) int64 {
	t.Helper()
	cs := campaign.New(e.db, e.settings, e.leads, e.guard, e.log, e.clock)
	c, err := cs.Save(t.Context(), campaign.Campaign{Name: "Campaign " + name, Segment: "A", Source: "manual",
		Channel: "email", Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active"}, nil, nil)
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}
	en, err := cs.Enroll(t.Context(), leadID, c.ID)
	if err != nil {
		t.Fatalf("enrolling lead: %v", err)
	}
	if _, err := e.db.ExecContext(t.Context(), `UPDATE enrollments SET status = 'active' WHERE id = ?`, en.ID); err != nil {
		t.Fatalf("activating enrolment: %v", err)
	}
	return en.ID
}

func (e *env) insert(t *testing.T, m message.Message) int64 {
	t.Helper()
	id, err := e.messages.Insert(t.Context(), m)
	if err != nil {
		t.Fatalf("inserting message: %v", err)
	}
	return id
}

// deliver puts a message dated now in mailbox 1's inbox.
func (e *env) deliver(header, body string) {
	e.deliverTo("outreach@example.com", header, body)
}

// deliverTo puts a message dated now in the inbox of the mailbox address.
func (e *env) deliverTo(address, header, body string) {
	e.srv.DeliverTo(address, "Date: "+e.clock.Now().Format(time.RFC1123Z)+"\n"+header+"\n\n"+body)
}

// replyFrom delivers a reply from address to the bot's first message to
// name, with Message-ID id.
func (e *env) replyFrom(address, name, id, body string) {
	e.deliver("From: "+address+"\nTo: outreach@example.com\nMessage-ID: <"+id+">\nIn-Reply-To: <"+firstID(name)+
		">\nReferences: <"+firstID(name)+">\nSubject: Re: Quick idea", body)
}

func (e *env) refresh(t *testing.T) {
	t.Helper()
	if err := e.inbox.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
}

// stored returns the message with external id, failing when there is none.
func (e *env) stored(t *testing.T, externalID string) message.Message {
	t.Helper()
	m, ok, err := e.messages.FindByExternalID(t.Context(), externalID)
	if err != nil || !ok {
		t.Fatalf("message %s: found %v, %v", externalID, ok, err)
	}
	return m
}

// classify runs inbox.classify for message id.
func (e *env) classify(t *testing.T, id int64) error {
	t.Helper()
	payload, _ := json.Marshal(map[string]int64{"message_id": id})
	return e.inbox.HandleClassify(t.Context(), payload)
}

// received seeds a lead called name, delivers body as its reply, refreshes,
// and returns the lead and the stored reply.
func (e *env) received(t *testing.T, name, body string) (seeded, message.Message) {
	t.Helper()
	s := e.contacted(t, name)
	e.replyFrom(s.address, name, "reply."+name+"@example.net", body)
	e.refresh(t)
	return s, e.stored(t, "reply."+name+"@example.net")
}

func (e *env) enrollment(t *testing.T, id int64) (status, reason string) {
	t.Helper()
	err := e.db.QueryRowContext(t.Context(), `SELECT status, stop_reason FROM enrollments WHERE id = ?`, id).
		Scan(&status, &reason)
	if err != nil {
		t.Fatalf("reading enrolment %d: %v", id, err)
	}
	return status, reason
}

func (e *env) stage(t *testing.T, leadID int64) leads.Stage {
	t.Helper()
	l, err := e.leads.Get(t.Context(), leadID)
	if err != nil {
		t.Fatalf("reading lead %d: %v", leadID, err)
	}
	return l.Stage
}

func (e *env) suppressed(t *testing.T, leadID int64, to string) safety.Match {
	t.Helper()
	m, err := e.guard.Suppressed(t.Context(), leadID, to)
	if err != nil {
		t.Fatalf("Suppressed: %v", err)
	}
	return m
}

// count returns the single integer query selects.
func (e *env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// alerts returns the titles of alerts of kind for leadID.
func (e *env) alerts(t *testing.T, kind string, leadID int64) []string {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(), `SELECT title FROM alerts WHERE kind = ? AND lead_id = ? ORDER BY id`,
		kind, leadID)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	defer rows.Close()
	var titles []string
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatalf("scanning alert: %v", err)
		}
		titles = append(titles, title)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	return titles
}

// replyDrafts returns the reply drafts submitted for leadID with whether each
// one's approval item is urgent.
func (e *env) replyDrafts(t *testing.T, leadID int64) (drafts []message.Message, urgent []bool) {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(), `SELECT am.message_id, i.urgent FROM approval_items i
		JOIN approval_messages am ON am.item_id = i.id WHERE i.kind = 'reply' AND i.lead_id = ? ORDER BY i.id`, leadID)
	if err != nil {
		t.Fatalf("listing reply items: %v", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var u bool
		if err := rows.Scan(&id, &u); err != nil {
			t.Fatalf("scanning reply item: %v", err)
		}
		ids, urgent = append(ids, id), append(urgent, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("listing reply items: %v", err)
	}
	for _, id := range ids {
		m, err := e.messages.Get(t.Context(), id)
		if err != nil {
			t.Fatalf("reading draft: %v", err)
		}
		drafts = append(drafts, m)
	}
	return drafts, urgent
}

// job returns the payload and run time of the queued job with dedupe key.
func (e *env) job(t *testing.T, kind, key string) (payload string, runAt time.Time, ok bool) {
	t.Helper()
	var ms int64
	err := e.db.QueryRowContext(t.Context(), `SELECT payload_json, run_at FROM jobs WHERE kind = ? AND dedupe_key = ?`,
		kind, key).Scan(&payload, &ms)
	if err == sql.ErrNoRows {
		return "", time.Time{}, false
	}
	if err != nil {
		t.Fatalf("reading job %s: %v", key, err)
	}
	return payload, store.FromMs(ms), true
}
