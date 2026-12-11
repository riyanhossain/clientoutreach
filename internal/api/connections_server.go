package api

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// mailServer is the owner's mail server, which own_server mailboxes connect
// to and the domain checks look up records against, and how many of today's
// Ceiling messages to leads this agent's own_server mailboxes sent.
type mailServer struct {
	Host      string `json:"host"`
	IPv4      string `json:"ipv4"`
	SentToday int    `json:"sent_today"`
	Ceiling   int    `json:"ceiling"`
}

// mailServerForm is the mail server the owner types.
type mailServerForm struct {
	Host string `json:"host"`
	IPv4 string `json:"ipv4"`
}

// domainPanel is the preflight of one domain that own_server mailboxes send
// from (architecture-fleet §13.3), in the order of the mail server guide:
// check the records, send a test, say whether it arrived.
type domainPanel struct {
	Domain    string     `json:"domain"`
	State     string     `json:"state"`
	Tone      string     `json:"tone"`
	CheckedAt string     `json:"checked_at"`
	Selector  string     `json:"selector"`
	Checks    []checkRow `json:"checks"`
	Checked   bool       `json:"checked"`   // the records were looked up at least once
	TestNote  string     `json:"test_note"` // when the test went, and when it arrived
	Waiting   bool       `json:"waiting"`   // a test went and waits for the owner's word
	Arrived   bool       `json:"arrived"`
}

// checkRow is one record's outcome, in the words of the guide.
type checkRow struct {
	What    string `json:"what"`
	Record  string `json:"record"`
	Problem string `json:"problem"`
	OK      bool   `json:"ok"`
}

// addMailServer fills the mail server and a panel per own_server domain.
func addMailServer(ctx context.Context, svc app.Services, v *connectionsView, oc ownerClock) error {
	var srv settings.MailServer
	if err := svc.Settings.Get(ctx, "mail_server", &srv); err != nil {
		return err
	}
	v.Server = mailServer{Host: srv.Host, IPv4: srv.IPv4, Ceiling: safety.ServerCeiling}
	// As the guard counts: a send that failed did not go out.
	err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger l JOIN mailboxes m ON m.id = l.mailbox_id
		WHERE m.way = 'own_server' AND l.intent_at >= ? AND l.failed_at IS NULL`,
		store.Ms(oc.dayStart())).Scan(&v.Server.SentToday)
	if err != nil {
		return fmt.Errorf("counting today's own-server sends: %w", err)
	}
	domains, err := ownDomains(ctx, svc)
	if err != nil {
		return err
	}
	for _, name := range domains {
		p := domainPanel{Domain: name, State: "Not checked yet", Tone: "warning", Checks: []checkRow{}}
		d, checked, err := findDomain(ctx, svc, name)
		if err != nil {
			return err
		}
		if checked {
			p = checkedPanel(d, srv, oc)
		}
		v.Domains = append(v.Domains, p)
	}
	return nil
}

func checkedPanel(d pool.Domain, srv settings.MailServer, oc ownerClock) domainPanel {
	p := domainPanel{Domain: d.Domain, State: "Not ready", Tone: "warning", Checked: true,
		CheckedAt: "Checked " + oc.when(d.CheckedAt), Selector: d.DKIMSelector, Checks: []checkRow{}}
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
		p.TestNote = "sent " + oc.when(d.TestSentAt) + ", arrived " + oc.when(d.TestPassedAt)
	case !d.TestSentAt.IsZero():
		p.Waiting = true
		p.TestNote = "sent " + oc.when(d.TestSentAt) + ". Did it reach the inbox, not spam?"
	}
	if d.DNSOK && p.Arrived {
		p.State, p.Tone = "Ready", "positive"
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
func ownDomains(ctx context.Context, svc app.Services) ([]string, error) {
	mailboxes, err := svc.Pool.List(ctx)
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

// saveMailServer keeps the owner's mail server.
func saveMailServer(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var in mailServerForm
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	srv := settings.MailServer{Host: strings.ToLower(strings.TrimSpace(in.Host)), IPv4: strings.TrimSpace(in.IPv4)}
	if err := srv.Validate(); err != nil {
		writeJSON(w, http.StatusOK, testFailed(err.Error()))
		return
	}
	if err := saveSetting(r.Context(), svc, "mail_server", srv); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, testResult{OK: true})
}

// checkDomain queues the mailbox.preflight job, which looks the domain's
// records up with the selector the owner typed.
func checkDomain(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var in struct {
		DKIMSelector string `json:"dkim_selector"`
	}
	domain, ok := ownDomain(w, r, svc, &in)
	if !ok {
		return
	}
	selector := strings.TrimSpace(in.DKIMSelector)
	if selector == "" {
		writeJSON(w, http.StatusOK, testFailed("Enter the RSA key's selector from the mail server guide, then check."))
		return
	}
	payload := map[string]string{"domain": domain, "dkim_selector": selector}
	if _, err := svc.Jobs.Enqueue(r.Context(), "mailbox.preflight", payload); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, testResult{OK: true,
		Lines: []string{"Checking the records now. What was found shows here in a minute."}})
}

// sendDomainTest sends the domain's test message to the address the owner
// typed, and only to it.
func sendDomainTest(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var in struct {
		To string `json:"to"`
	}
	domain, ok := ownDomain(w, r, svc, &in)
	if !ok {
		return
	}
	to := strings.TrimSpace(in.To)
	problem, err := sendTest(r.Context(), svc, domain, to)
	if err != nil {
		internalError(w, r, err)
		return
	}
	res := testResult{OK: true, Lines: []string{"Sent to " + to + ". Look for it, then say below whether it arrived."}}
	if problem != "" {
		res = testFailed(problem)
	}
	writeJSON(w, http.StatusOK, res)
}

// sendTest sends domain's preflight test from one of its mailboxes to to
// through the guard, as every message goes (invariant 1), and notes it sent.
// It returns why the test did not go, in the owner's words, or "".
func sendTest(ctx context.Context, svc app.Services, domain, to string) (string, error) {
	if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
		return "Type an address of your own to send the test to, such as you@example.com.", nil
	}
	if _, checked, err := findDomain(ctx, svc, domain); err != nil || !checked {
		return "Check the domain's records before sending a test.", err
	}
	mailboxes, err := svc.Pool.List(ctx)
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
	decision, err := svc.Guard.Authorize(ctx, safety.Send{Channel: "email", Action: "preflight_test", MailboxID: id, To: to})
	if err != nil {
		return "", err
	}
	if !decision.Allowed {
		oc, err := ownerClockOf(ctx, svc)
		return testRefusal(decision, oc), err
	}
	if err := svc.Sequences.SendPreflightTest(ctx, id, to); err != nil {
		return "The test did not go out: " + err.Error() + ".", nil
	}
	return "", svc.Pool.RecordTestSent(ctx, domain)
}

// testRefusal says why the guard refused a test.
func testRefusal(d safety.Decision, oc ownerClock) string {
	switch d.Reason {
	case "preflight_to_lead":
		return "That address belongs to a lead or a lead's business. Send the test to an address of your own."
	case "suppressed", "suppressed_possible", "fleet_suppressed":
		return "That address is on the do-not-contact list. Send the test to an address of your own."
	case "cap_reached":
		return "A test from this domain went out less than an hour ago. The next can go at " + oc.when(d.RetryAt) + "."
	case "paused":
		return "The agent is paused. Resume it, then send the test."
	case "channel_stopped":
		return "Email is off. Turn it on under Channels, then send the test."
	case "mailbox_paused":
		return "That mailbox is paused. Resume it first."
	case "fleet_unreachable":
		return "The shared do-not-contact list did not answer. Try again in a few minutes."
	}
	return "The test was refused (" + d.Reason + ")."
}

// confirmDomainTest records the owner's word that the test arrived, the
// last step before the domain's mailboxes are Ready.
func confirmDomainTest(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	domain, ok := ownDomain(w, r, svc, nil)
	if !ok {
		return
	}
	d, checked, err := findDomain(r.Context(), svc, domain)
	if err == nil && checked && !d.TestSentAt.IsZero() {
		err = svc.Pool.ConfirmTest(r.Context(), domain)
	} else if err == nil {
		writeJSON(w, http.StatusOK, testFailed("Send a test message before confirming it arrived."))
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, testResult{OK: true})
}

// findDomain returns domain's preflight, which exists once its records
// were checked.
func findDomain(ctx context.Context, svc app.Services, domain string) (pool.Domain, bool, error) {
	saved, err := svc.Pool.Domains(ctx)
	if err != nil {
		return pool.Domain{}, false, err
	}
	i := slices.IndexFunc(saved, func(d pool.Domain) bool { return d.Domain == domain })
	if i < 0 {
		return pool.Domain{}, false, nil
	}
	return saved[i], true, nil
}

// ownDomain returns the domain {domain}, answering 404 unless an own_server
// mailbox in the pool sends from it, and reads the body into in unless in
// is nil.
func ownDomain(w http.ResponseWriter, r *http.Request, svc app.Services, in any) (string, bool) {
	if in != nil {
		if err := readJSON(r, in); err != nil {
			badRequest(w, "bad_json", err.Error())
			return "", false
		}
	}
	domains, err := ownDomains(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return "", false
	}
	domain := strings.ToLower(r.PathValue("domain"))
	if !slices.Contains(domains, domain) {
		notFound(w, "no_such_domain", "No mailbox of this agent's own server sends from this domain.")
		return "", false
	}
	return domain, true
}
