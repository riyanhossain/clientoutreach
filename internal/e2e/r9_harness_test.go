package e2e

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// The R9 install's domains. The company's mail shares the owner's server
// (serverHost) with the outreach domain (poolDomain), and Outreach must never
// send from it. lapsedDomain publishes a null MX; slowDomain's DNS server
// times out until the test lets it answer.
const (
	companyDomain = "company.example.org"
	lapsedDomain  = "lapsed.example.net"
	slowDomain    = "slowdns.example.net"
)

// r9 is the R9 exit check's install (architecture-r9 §15): the web app on a
// fresh install with a company domain, every agent the owner creates built
// with the same fakes: DNS, sites, a Searcher, the model and one mail server.
// The embedded harness points at one agent at a time (switchTo).
type r9 struct {
	*webApp
	dns    *r9DNS
	search *r9Search
	sites  *r9Sites
	models models
}

func newR9(t *testing.T) *r9 {
	t.Helper()
	w := newWebApp(t)
	r := &r9{webApp: w, dns: &r9DNS{}, search: &r9Search{results: map[string][]verify.Result{}},
		sites: &r9Sites{names: map[string]string{}, fallback: w.places.serveSite}, models: r9Models()}
	site := httptest.NewServer(r.sites)
	t.Cleanup(site.Close)
	// The servers only: every mailbox is one the owner adds on Connections.
	mail := w.mail.Config
	w.opts.Email = &email.Config{IMAPAddr: mail.IMAPAddr, SMTPAddr: mail.SMTPAddr, OwnerName: mail.OwnerName,
		RootCAs: mail.RootCAs}
	w.opts.Model, w.opts.SiteClient, w.opts.Resolver = r.models, siteClient(site), r.dns
	w.opts.CompanyDomain, w.opts.Searcher = companyDomain, r.search
	return r
}

// r9Models answers every task the scenario uses, generously: about fifty
// leads are scored, verified and drafted.
func r9Models() models {
	n := func(reply string) *llmtest.Fake { return llmtest.NewFake(slices.Repeat([]string{reply}, 300)...) }
	return models{"score": n(scoreReply), "draft": n(draftReply), "classify": n(interestedReply),
		"reply": n(replyDraft), "review": n(factCheckReply), "verify.lead": n(verifyReply)}
}

// calls counts the calls made to each model fake, by task or prompt.
func (r *r9) calls() map[string]int {
	out := map[string]int{}
	for task, f := range r.models {
		out[string(task)] = len(f.Requests())
	}
	return out
}

// r9DNS is fakeDNS with two of the leads' domains broken: lapsedDomain has a
// null MX (RFC 7505) and slowDomain's lookups time out until answers is set.
type r9DNS struct {
	fakeDNS
	answers atomic.Bool
}

func (d *r9DNS) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	switch {
	case name == lapsedDomain:
		return []*net.MX{{Host: ".", Pref: 0}}, nil
	case name == slowDomain && !d.answers.Load():
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
	return d.fakeDNS.LookupMX(ctx, name)
}

// r9Search is the install's web searcher: it answers the queries it was given
// results for, nothing for the rest, and an error for all while failing.
type r9Search struct {
	mu      sync.Mutex
	results map[string][]verify.Result
	failing bool
}

func (s *r9Search) Search(_ context.Context, query string) ([]verify.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failing {
		return nil, errors.New("every search engine is suspended")
	}
	return s.results[query], nil
}

func (s *r9Search) set(query string, results ...verify.Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[query] = results
}

func (s *r9Search) fail() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failing = true
}

// r9Sites is every lead's website. A host given a page shows it; any other is
// the map data's site, as places.serveSite serves it.
type r9Sites struct {
	mu       sync.Mutex
	names    map[string]string // host → the page's text
	fallback http.HandlerFunc
}

// add gives b's host a home page with no viewport meta tag, so the site check
// finds not_mobile, that names b and says text.
func (s *r9Sites) add(b business, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names[b.host] = fmt.Sprintf(`<!doctype html><html><head><title>%[1]s</title></head><body>
<h1>Welcome to %[1]s</h1><p>%[2]s</p></body></html>`, html.EscapeString(b.name), html.EscapeString(text))
}

func (s *r9Sites) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	page, ok := s.names[r.Host]
	s.mu.Unlock()
	switch {
	case !ok:
		s.fallback(w, r)
	case r.URL.Path != "/":
		http.NotFound(w, r)
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	}
}

// createAgent creates an agent on the Agents screen and readies it as the
// owner does on its Settings screens: the profile and the working hours.
// The harness then points at it.
func (r *r9) createAgent(name string) {
	r.t.Helper()
	var a struct {
		ID string `json:"id"`
	}
	r.owner.expect(http.MethodPost, "/api/agents", map[string]string{"name": name, "goal": "book_calls"}, &a,
		http.StatusCreated)
	id := a.ID
	r.ids = append(r.ids, id)
	r.switchTo(id)
	// Registered after the agents' stop, so it runs before it. The agent is
	// looked up then, since a restart replaces it.
	r.root.Cleanup(func() {
		if a, ok := r.host.Agent(id); ok {
			r.app = a
			r.requireNoFailedJobs()
		}
	})
	r.do(http.MethodPatch, "/settings/profile", map[string]any{"name": profile.Name,
		"business_name": profile.BusinessName, "business_address": profile.BusinessAddress,
		"services": profile.Services}, nil)
	r.do(http.MethodPatch, "/settings", map[string]any{"working_hours": map[string]any{
		"timezone": workingHours.Timezone, "start_hour": workingHours.StartHour, "end_hour": workingHours.EndHour,
		"weekdays": workingHours.Weekdays}}, nil)
}

// switchTo points the harness at the running agent id.
func (r *r9) switchTo(id string) {
	r.t.Helper()
	a, ok := r.host.Agent(id)
	if !ok {
		r.t.Fatalf("agent %s is not running", id)
	}
	r.id, r.app = id, a
}

// addMailboxes sets the agent up to send from the owner's mail server, as
// the mail server runbook has the owner do on Connections: the server, a
// mailbox at each address, email turned on, and the outreach domain's
// preflight checked, tested and confirmed.
func (r *r9) addMailboxes(addresses ...string) {
	r.t.Helper()
	r.postOK("/connections/server", map[string]string{"host": serverHost, "ipv4": serverIPv4})
	for _, address := range addresses {
		password := "emailtest-" + address
		r.mail.AddMailbox(address, address, password)
		r.postOK("/connections/mailboxes", r.mailbox(address, password))
	}
	r.turnOnEmail()
	domain := "/connections/domains/" + poolDomain
	r.postOK(domain+"/check", map[string]string{"dkim_selector": dkimKeyName})
	r.runAll()
	before := len(r.mail.Sent())
	r.postOK(domain+"/test", map[string]string{"to": testTo})
	if sent := r.mail.Sent(); len(sent) != before+1 || !slices.Equal(sent[before].To, []string{testTo}) {
		r.t.Fatalf("the preflight test did not reach %s: %d messages after %d", testTo, len(sent), before)
	}
	r.postOK(domain+"/arrived", nil)
}

// mailbox is the Connections form for an own_server mailbox at address.
func (r *r9) mailbox(address, password string) map[string]string {
	return map[string]string{"way": "own_server", "address": address, "login": address, "password": password,
		"imap_addr": r.mail.Config.IMAPAddr, "smtp_addr": r.mail.Config.SMTPAddr}
}

// runAll runs every due schedule and job of every running agent once.
func (r *r9) runAll() {
	r.t.Helper()
	for _, id := range r.ids {
		if a, ok := r.host.Agent(id); ok {
			_, err := a.Jobs().RunOnce(r.ctx)
			r.check(err, "running agent "+id+"'s queue")
		}
	}
}

// pass moves the clock on by d, then runs every agent's queue once, and
// again at each spaced send job's own time within the next tick, as the
// service's loop runs them. Run together with the next tick's sends instead,
// a mailbox's two sends would fall inside its 90-second gap.
func (r *r9) pass(d time.Duration) {
	r.t.Helper()
	r.clock.Advance(d)
	r.runAll()
	for {
		now := r.clock.Now()
		next := now.Add(tick)
		for _, id := range r.ids {
			a, ok := r.host.Agent(id)
			if !ok {
				continue
			}
			var at sql.NullInt64
			r.check(a.DB().QueryRowContext(r.ctx, `SELECT MIN(run_at) FROM jobs WHERE kind = 'message.send'
				AND status = 'queued' AND run_at > ? AND run_at < ?`, store.Ms(now), store.Ms(next)).Scan(&at),
				"finding spaced sends")
			if at.Valid && store.FromMs(at.Int64).Before(next) {
				next = store.FromMs(at.Int64)
			}
		}
		if next.Equal(now.Add(tick)) {
			return
		}
		r.clock.Advance(next.Sub(now))
		r.runAll()
	}
}

// runUntil runs the agents, moving the clock by nextStep, until done reports
// true, failing past deadline.
func (r *r9) runUntil(deadline time.Time, what string, done func() bool) {
	r.t.Helper()
	for !done() {
		if r.clock.Now().After(deadline) {
			r.t.Fatalf("by %v: %s did not happen", deadline, what)
		}
		r.pass(min(r.nextStep(), max(tick, deadline.Sub(r.clock.Now()))))
	}
}

// settle runs the agents until at, as runUntil does, so weeks pass quickly.
func (r *r9) settle(at time.Time) {
	r.t.Helper()
	for r.clock.Now().Before(at) {
		r.pass(min(r.nextStep(), at.Sub(r.clock.Now())))
	}
}

// nextStep is how far to move the clock: to the current agent's next
// scheduled send, as nextOutreachStep finds it, or an hour, for the hourly
// jobs, when it has no message planned at all.
func (r *r9) nextStep() time.Duration {
	r.t.Helper()
	step := r.nextOutreachStep()
	if step > tick {
		return step
	}
	var planned bool
	r.check(r.db().QueryRowContext(r.ctx, `SELECT EXISTS (SELECT 1 FROM messages m
		LEFT JOIN enrollments e ON e.id = m.enrollment_id
		WHERE m.direction = 'out' AND m.status IN ('approved', 'scheduled', 'sending')
			AND (m.enrollment_id IS NULL OR e.status = 'active'))`).Scan(&planned), "checking planned messages")
	if planned {
		return tick
	}
	return time.Hour
}

// sentTo counts the messages the mail server received for b.
func (r *r9) sentTo(b business) int {
	return len(slices.DeleteFunc(r.outreach(), func(m emailtest.RawMessage) bool { return !slices.Contains(m.To, b.address()) }))
}

// lastTo is the latest message the mail server received for b.
func (r *r9) lastTo(b business) emailtest.RawMessage {
	r.t.Helper()
	sent := r.outreach()
	for _, m := range slices.Backward(sent) {
		if slices.Contains(m.To, b.address()) {
			return m
		}
	}
	r.t.Fatalf("the mail server received nothing for %s", b.address())
	return emailtest.RawMessage{}
}

// nextWeekday returns the first day on or after t that is wd, at hour:00.
func nextWeekday(t time.Time, wd time.Weekday, hour int) time.Time {
	for t.Weekday() != wd {
		t = t.AddDate(0, 0, 1)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, time.UTC)
}
