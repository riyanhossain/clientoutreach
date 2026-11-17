package web_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// passing is a preflight in which every record was found.
var passing = mailcheck.Result{Checks: []mailcheck.Check{{Record: mailcheck.MX, OK: true}, {Record: mailcheck.SPF, OK: true},
	{Record: mailcheck.DKIM, OK: true}, {Record: mailcheck.DMARC, OK: true}, {Record: mailcheck.PTR, OK: true}}}

// checked stores res as domain's finished preflight, as the
// mailbox.preflight job does.
func (f connFixture) checked(t *testing.T, domain string, res mailcheck.Result) {
	t.Helper()
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("encoding the result: %v", err)
	}
	_, err = f.db.ExecContext(t.Context(), `INSERT INTO mail_domains (domain, dkim_selector, checked_at, dns_ok, result_json)
		VALUES (?, 'mail', ?, ?, ?)`, domain, store.Ms(f.clk.Now()), res.OK(), string(raw))
	if err != nil {
		t.Fatalf("storing the preflight of %s: %v", domain, err)
	}
}

// ownServer adds an own_server mailbox at address on the fake servers,
// with the owner's mail server set and email turned on.
func (f connFixture) ownServer(t *testing.T, address string) {
	t.Helper()
	f.setMailServer(t)
	if err := f.guard.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("turning email on: %v", err)
	}
	m := f.mail.AddMailbox(address, address, "password-of-"+address)
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", addForm("own_server", m)))
}

func (f connFixture) sendTest(t *testing.T, domain, to string) string {
	t.Helper()
	return text(okBody(t, f.postForm(t, "/settings/connections/domains/"+domain+"/test", url.Values{"to": {to}})))
}

func TestPreflightPerDomain(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.ownServer(t, "anna@one.example")
	f.ownServer(t, "ben@two.example")
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes",
		addForm("gmail", f.mail.AddMailbox("hello@example.com", "hello@example.com", "gmail-password"))))

	page := text(okBody(t, f.postForm(t, "/settings/connections/domains/one.example/check", url.Values{"dkim_selector": {" mail "}})))

	if !strings.Contains(page, "Checking") {
		t.Errorf("the page does not say the check is running:\n%s", page)
	}
	var payloads []string
	rows, err := f.db.QueryContext(t.Context(), `SELECT payload_json FROM jobs WHERE kind = 'mailbox.preflight'`)
	if err != nil {
		t.Fatalf("reading jobs: %v", err)
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatalf("reading jobs: %v", err)
		}
		payloads = append(payloads, p)
	}
	rows.Close()
	if len(payloads) != 1 || payloads[0] != `{"dkim_selector":"mail","domain":"one.example"}` {
		t.Errorf("preflight jobs = %v, want one for one.example with its selector", payloads)
	}
	if resp := f.postForm(t, "/settings/connections/domains/example.com/check", url.Values{"dkim_selector": {"mail"}}); resp.StatusCode != 404 {
		t.Errorf("checking a Gmail mailbox's domain: status %d, want 404", resp.StatusCode)
	}

	f.checked(t, "one.example", passing)
	failing := mailcheck.Result{Checks: append([]mailcheck.Check(nil), passing.Checks...)}
	failing.Checks[3] = mailcheck.Check{Record: mailcheck.DMARC, Problem: "No DMARC record was found."}
	f.checked(t, "two.example", failing)
	// Both tests arrive, but only one.example's records all passed.
	for _, domain := range []string{"one.example", "two.example"} {
		f.sendTest(t, domain, "me@example.org")
		redirectTo(t, f.postForm(t, "/settings/connections/domains/"+domain+"/arrived", nil))
	}

	html := f.get(t, "/settings/connections")
	if one := element(t, html, "section", `aria-label="one.example"`); !strings.Contains(one, "Ready") ||
		strings.Contains(one, "Not ready") || !strings.Contains(one, "Arrived") {
		t.Errorf("one.example's panel = %q, want ready with its test arrived", one)
	}
	if two := element(t, html, "section", `aria-label="two.example"`); !strings.Contains(two, "Not ready") ||
		!strings.Contains(two, "No DMARC record was found.") {
		t.Errorf("two.example's panel = %q, want not ready, naming the missing record", two)
	}
	if strings.Contains(html, `aria-label="example.com"`) {
		t.Error("a Gmail mailbox's domain has a preflight panel")
	}
	for id, want := range map[int64]bool{1: true, 2: false} {
		if ready, _, err := f.pool.Ready(t.Context(), id); err != nil || ready != want {
			t.Errorf("mailbox %d Ready = %v, %v; want %v", id, ready, err, want)
		}
	}
}

func TestTestMessageOnlyToAnAddressTheOwnerTyped(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.ownServer(t, "anna@one.example")
	f.checked(t, "one.example", passing)
	_, err := f.db.ExecContext(t.Context(), `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage,
		score_reason, source, source_ref, created_at, updated_at) VALUES ('business', 'Example Dental',
		'https://lead.example', 'lead.example', 'US', 'Austin', 'A', 'found', '', 'manual', '1', 0, 0)`)
	if err != nil {
		t.Fatalf("adding a lead: %v", err)
	}

	page := f.get(t, "/settings/connections")
	at := strings.Index(page, `name="to"`)
	if at < 0 {
		t.Fatal("the page has no field for the test's address")
	}
	if field := page[strings.LastIndex(page[:at], "<input"):]; strings.Contains(field[:strings.Index(field, ">")], "@") {
		t.Errorf("the test's address is filled in for the owner: %s", field[:strings.Index(field, ">")])
	}
	for to, want := range map[string]string{
		"":                  "Type an address of your own",
		"not an address":    "Type an address of your own",
		"info@lead.example": "belongs to a lead",
	} {
		if body := f.sendTest(t, "one.example", to); !strings.Contains(body, want) {
			t.Errorf("a test to %q: page lacks %q:\n%s", to, want, body)
		}
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Fatalf("%d messages went out for refused tests, want none", n)
	}

	if body := f.sendTest(t, "one.example", "me@example.org"); !strings.Contains(body, "Sent to me@example.org") {
		t.Errorf("the page does not say the test went out:\n%s", body)
	}

	sent := f.mail.Sent()
	if len(sent) != 1 || len(sent[0].To) != 1 || sent[0].To[0] != "me@example.org" || sent[0].From != "anna@one.example" {
		t.Fatalf("sent = %+v, want one message from anna@one.example to me@example.org only", sent)
	}
	domains, err := f.pool.Domains(t.Context())
	if err != nil || len(domains) != 1 || domains[0].TestSentAt.IsZero() {
		t.Errorf("domains = %+v, %v; want one.example's test recorded as sent", domains, err)
	}
}

func TestOwnServerOnlyBotCanTurnEmailOnAndTestButNotWriteToLeadsUntilReady(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.ownServer(t, "anna@one.example")
	if err := f.guard.StopChannel(t.Context(), "email", "the owner turned it off"); err != nil {
		t.Fatalf("turning email off: %v", err)
	}
	f.checked(t, "one.example", passing)

	if got := redirectTo(t, f.postForm(t, "/channels/email/resume", nil)); got != "/channels" {
		t.Fatalf("Turn on email: redirect to %q, want /channels", got)
	}
	if body := f.sendTest(t, "one.example", "me@example.org"); !strings.Contains(body, "Sent to me@example.org") {
		t.Fatalf("the test did not go out:\n%s", body)
	}

	d, err := f.guard.Authorize(t.Context(), safety.Send{Channel: "email", Action: "first_contact", MailboxID: 1,
		To: "info@lead.example"})
	if err != nil || d.Allowed || d.Reason != "mailbox_not_ready" {
		t.Errorf("first contact = %+v, %v; want refused with mailbox_not_ready until the test is confirmed", d, err)
	}
}
