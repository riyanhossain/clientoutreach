package web

import (
	"context"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// domainPanel is the preflight of one domain that own_server mailboxes send
// from (architecture-fleet §13.3), in the order of docs/runbooks/mail-server.md
// step 7: check the records, send a test, say whether it arrived.
type domainPanel struct {
	Domain, State, StateClass string
	CheckedAt, Selector       string
	Checks                    []checkRow
	Checked                   bool   // the records were looked up at least once
	TestNote                  string // when the test went, and when it arrived
	Waiting, Arrived          bool   // a test went and waits for the owner's word, or arrived
	Result                    *testResult
	TestTo                    string // the test's address as the owner typed it
}

// checkRow is one record's outcome, in the words of the runbook.
type checkRow struct {
	What, Record, Problem string
	OK                    bool
}

// fillPreflight fills the mail-server panel and a panel per own_server domain.
func (s *Server) fillPreflight(ctx context.Context, v *connectionsView, now time.Time, in connectionsInput) error {
	var srv settings.MailServer
	if err := s.d.Settings.Get(ctx, "mail_server", &srv); err != nil {
		return err
	}
	v.Server = srv
	if in.server != nil {
		v.Server = *in.server
	}
	domains, err := s.ownDomains(ctx)
	if err != nil {
		return err
	}
	for _, name := range domains {
		p := domainPanel{Domain: name, State: "Not checked yet", StateClass: "warn"}
		d, checked, err := s.findDomain(ctx, name)
		if err != nil {
			return err
		}
		if checked {
			p = checkedPanel(d, srv, now)
		}
		if name == in.domain {
			p.Result, p.TestTo = in.domainResult, in.testTo
		}
		v.Domains = append(v.Domains, p)
	}
	return nil
}

func checkedPanel(d pool.Domain, srv settings.MailServer, now time.Time) domainPanel {
	p := domainPanel{Domain: d.Domain, State: "Not ready", StateClass: "warn", Checked: true,
		CheckedAt: "Checked " + when(d.CheckedAt, now), Selector: d.DKIMSelector}
	for _, c := range d.Result.Checks {
		row := checkRow{What: recordWords(c.Record, d.DKIMSelector, srv), Record: c.Record, OK: c.OK, Problem: c.Problem}
		if c.Record == mailcheck.PTR {
			row.Record = "Reverse name"
		}
		p.Checks = append(p.Checks, row)
	}
	switch {
	case !d.TestPassedAt.IsZero():
		p.Arrived = true
		p.TestNote = "sent " + when(d.TestSentAt, now) + ", arrived " + when(d.TestPassedAt, now)
	case !d.TestSentAt.IsZero():
		p.Waiting = true
		p.TestNote = "sent " + when(d.TestSentAt, now) + ". Did it reach the inbox, not spam?"
	}
	if d.DNSOK && p.Arrived {
		p.State, p.StateClass = "Ready", "pos"
	}
	return p
}

// recordWords says what a record does, as the mail server guide explains it.
func recordWords(record, selector string, srv settings.MailServer) string {
	switch record {
	case mailcheck.MX:
		return "Receives mail for the domain"
	case mailcheck.SPF:
		return "Allows " + srv.IPv4 + " to send for it"
	case mailcheck.DKIM:
		return `Signing key, under the name "` + selector + `"`
	case mailcheck.DMARC:
		return "Tells receivers what to do with mail that fails"
	case mailcheck.PTR:
		return srv.IPv4 + " is named " + srv.Host + ", which points back to it"
	}
	return record
}

// ownDomains are the domains of the pool's own_server mailboxes, in the
// order their first mailbox was added.
func (s *Server) ownDomains(ctx context.Context) ([]string, error) {
	mailboxes, err := s.d.Pool.List(ctx)
	if err != nil {
		return nil, err
	}
	var domains []string
	for _, m := range mailboxes {
		if m.Way == "own_server" && !slices.Contains(domains, m.Domain) {
			domains = append(domains, m.Domain)
		}
	}
	return domains, nil
}

// saveMailServer keeps the owner's mail server, which own_server mailboxes
// connect to and the preflight checks against.
func (s *Server) saveMailServer(w http.ResponseWriter, r *http.Request) {
	srv := settings.MailServer{Host: strings.ToLower(strings.TrimSpace(r.PostFormValue("host"))),
		IPv4: strings.TrimSpace(r.PostFormValue("ipv4"))}
	if err := srv.Validate(); err != nil {
		s.renderConnections(w, r, connectionsInput{server: &srv, serverTest: failed(err.Error())})
		return
	}
	s.keep(w, r, refusedAsError(s.saveSettings(r.Context(), []setting{{"mail_server", srv}})))
}

// checkDomain queues the mailbox.preflight job, which looks the domain's
// records up with the selector the owner typed.
func (s *Server) checkDomain(w http.ResponseWriter, r *http.Request) {
	domain, ok := s.ownDomain(w, r)
	if !ok {
		return
	}
	in := connectionsInput{domain: domain}
	selector := strings.TrimSpace(r.PostFormValue("dkim_selector"))
	if selector == "" {
		in.domainResult = failed("Enter the RSA key's selector from the mail server guide, then check.")
		s.renderConnections(w, r, in)
		return
	}
	payload := map[string]string{"domain": domain, "dkim_selector": selector}
	if _, err := s.d.Jobs.Enqueue(r.Context(), "mailbox.preflight", payload); err != nil {
		s.fail(w, r, err)
		return
	}
	in.domainResult = &testResult{OK: true, Lines: []string{"Checking the records now. Reload the page in a minute to see what was found."}}
	s.renderConnections(w, r, in)
}

// sendDomainTest sends the domain's test message to the address the owner
// typed, and only to it.
func (s *Server) sendDomainTest(w http.ResponseWriter, r *http.Request) {
	domain, ok := s.ownDomain(w, r)
	if !ok {
		return
	}
	to := strings.TrimSpace(r.PostFormValue("to"))
	problem, err := s.sendTest(r.Context(), domain, to)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in := connectionsInput{domain: domain, testTo: to,
		domainResult: &testResult{OK: true, Lines: []string{"Sent to " + to + ". Look for it, then say below whether it arrived."}}}
	if problem != "" {
		in.domainResult = failed(problem)
	}
	s.renderConnections(w, r, in)
}

// sendTest sends domain's preflight test from one of its mailboxes to to
// through the guard, as every message goes (invariant 1), and notes it sent.
// It returns why the test did not go, in the owner's words, or "".
func (s *Server) sendTest(ctx context.Context, domain, to string) (string, error) {
	if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
		return "Type an address of your own to send the test to, such as you@example.com.", nil
	}
	_, checked, err := s.findDomain(ctx, domain)
	if err != nil {
		return "", err
	}
	if !checked {
		return "Check the domain's records before sending a test.", nil
	}
	mailboxes, err := s.d.Pool.List(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(mailboxes, func(m pool.Mailbox) bool {
		return m.Way == "own_server" && m.Domain == domain && m.Status == "ok"
	})
	if i < 0 {
		return "Every mailbox on this domain is paused. Resume one first.", nil
	}
	id := mailboxes[i].ID
	decision, err := s.d.Guard.Authorize(ctx, safety.Send{Channel: "email", Action: "preflight_test", MailboxID: id, To: to})
	if err != nil {
		return "", err
	}
	if !decision.Allowed {
		now, err := s.now(ctx)
		return testRefusal(decision, now), err
	}
	if err := s.d.Sequences.SendPreflightTest(ctx, id, to); err != nil {
		return "The test did not go out: " + err.Error() + ".", nil
	}
	return "", s.d.Pool.RecordTestSent(ctx, domain)
}

// testRefusal says why the guard refused a test.
func testRefusal(d safety.Decision, now time.Time) string {
	switch d.Reason {
	case "preflight_to_lead":
		return "That address belongs to a lead or a lead's business. Send the test to an address of your own."
	case "suppressed", "suppressed_possible", "fleet_suppressed":
		return "That address is on the do-not-contact list. Send the test to an address of your own."
	case "cap_reached":
		return "A test from this domain went out less than an hour ago. The next can go at " + when(d.RetryAt, now) + "."
	case "paused":
		return "The bot is paused. Resume it, then send the test."
	case "channel_stopped":
		return "Email is off. Turn it on under Channels, then send the test."
	case "mailbox_paused":
		return "That mailbox is paused. Resume it first."
	case "fleet_unreachable":
		return "The fleet did not answer. Try again in a few minutes."
	}
	return "The test was refused (" + d.Reason + ")."
}

// confirmDomainTest records the owner's word that the test arrived, the
// last step before the domain's mailboxes are Ready.
func (s *Server) confirmDomainTest(w http.ResponseWriter, r *http.Request) {
	domain, ok := s.ownDomain(w, r)
	if !ok {
		return
	}
	d, checked, err := s.findDomain(r.Context(), domain)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !checked || d.TestSentAt.IsZero() {
		s.renderConnections(w, r, connectionsInput{domain: domain,
			domainResult: failed("Send a test message before confirming it arrived.")})
		return
	}
	s.keep(w, r, s.d.Pool.ConfirmTest(r.Context(), domain))
}

// findDomain returns domain's preflight, which exists once its records
// were checked.
func (s *Server) findDomain(ctx context.Context, domain string) (pool.Domain, bool, error) {
	saved, err := s.d.Pool.Domains(ctx)
	if err != nil {
		return pool.Domain{}, false, err
	}
	i := slices.IndexFunc(saved, func(d pool.Domain) bool { return d.Domain == domain })
	if i < 0 {
		return pool.Domain{}, false, nil
	}
	return saved[i], true, nil
}

// ownDomain returns the domain the path names, answering 404 unless an
// own_server mailbox in the pool sends from it.
func (s *Server) ownDomain(w http.ResponseWriter, r *http.Request) (string, bool) {
	domains, err := s.ownDomains(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return "", false
	}
	domain := strings.ToLower(r.PathValue("domain"))
	if !slices.Contains(domains, domain) {
		http.NotFound(w, r)
		return "", false
	}
	return domain, true
}
