package api

import (
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
)

// mailboxBody is the add-a-mailbox form for "any other mailbox" m.
func mailboxBody(m email.Config, password string) map[string]any {
	return map[string]any{"way": "other", "address": m.Address, "login": m.Login, "password": password,
		"imap_addr": m.IMAPAddr, "smtp_addr": m.SMTPAddr}
}

// addMailbox saves a mailbox on the fake servers to agent id's pool.
func (f *channelsFixture) addMailbox(id, address string) email.Config {
	f.t.Helper()
	m := f.mail.AddMailbox(address, address, knownPassword)
	if res := f.post(id, "/connections/mailboxes", mailboxBody(m, knownPassword)); !res.OK {
		f.t.Fatalf("adding %s: %+v", address, res)
	}
	return m
}

// listener counts the connections made to an address nothing should reach.
func listener(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			c.Close()
		}
	}()
	return ln.Addr().String(), &n
}

func TestMailboxTestBindsKeptPasswordToSavedServer(t *testing.T) {
	f := newChannelsFixture(t)
	m := f.addMailbox(f.a, "studio@example.com")
	elsewhere, reached := listener(t)

	moved := with(with(mailboxBody(m, ""), "imap_addr", elsewhere), "smtp_addr", elsewhere)
	if res := f.post(f.a, "/connections/mailboxes", with(moved, "test_only", true)); res.OK {
		t.Errorf("a test at other servers with no password typed = %+v, want refused", res)
	}
	stranger := mailboxBody(email.Config{Address: "new@example.com", Login: "new@example.com",
		IMAPAddr: elsewhere, SMTPAddr: elsewhere}, "")
	if res := f.post(f.a, "/connections/mailboxes", with(stranger, "test_only", true)); res.OK ||
		!strings.HasPrefix(res.Lines[0], "Enter the password.") {
		t.Errorf("a test of a new mailbox with no password typed = %+v, want it to ask for one", res)
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the other servers were reached %d times: a kept password may have gone there", n)
	}

	if res := f.post(f.a, "/connections/mailboxes", with(mailboxBody(m, ""), "test_only", true)); !res.OK {
		t.Errorf("a test of the saved mailbox with no password typed = %+v, want it to sign in", res)
	}
	if res := f.post(f.a, "/connections/mailboxes/1/test", nil); !res.OK ||
		res.Lines[0] != "Signed in to studio@example.com. Nothing was sent." {
		t.Errorf("Test sign-in = %+v", res)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("the tests sent %d messages, want none", n)
	}
}

func TestSaveMailboxAddsItToThePoolOnlyAfterATest(t *testing.T) {
	f := newChannelsFixture(t)
	m := f.mail.AddMailbox("studio@example.com", "studio@example.com", knownPassword)
	if res := f.post(f.a, "/connections/mailboxes", with(mailboxBody(m, knownPassword), "test_only", true)); !res.OK {
		t.Fatalf("testing the mailbox: %+v", res)
	}
	if res := f.post(f.a, "/connections/mailboxes", mailboxBody(m, "wrong-password")); res.OK ||
		res.Lines[0] != "The mailbox refused the login. Check the login and the password." {
		t.Errorf("saving with a wrong password = %+v, want refused", res)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if len(v.Mailboxes) != 0 {
		t.Fatalf("pool after a test and a refused save = %+v, want empty", v.Mailboxes)
	}

	f.addMailbox(f.a, "hello@example.com")
	f.get(f.a, "/connections", &v)
	row := v.Mailboxes[0]
	if len(v.Mailboxes) != 1 || row.Address != "hello@example.com" || row.Way != "Any other mailbox" ||
		row.State != "Ramping" || row.SentNote != "Ramp starts at first send" || !row.Password.Set {
		t.Errorf("pool = %+v, want the one mailbox with its password kept", v.Mailboxes)
	}
	if v.Summary != "1 mailbox is connected. The model is not." {
		t.Errorf("summary = %q", v.Summary)
	}
}

func TestMailboxCapOutsideOneToFiftyIsRefused(t *testing.T) {
	f := newChannelsFixture(t)
	m := f.mail.AddMailbox("studio@example.com", "studio@example.com", knownPassword)
	for _, cap := range []int{-1, 51} {
		res := f.post(f.a, "/connections/mailboxes", with(mailboxBody(m, knownPassword), "cap", cap))
		if res.OK || res.Lines[0] != "A mailbox sends between 1 and 50 new contacts a day." {
			t.Errorf("cap %d = %+v, want refused", cap, res)
		}
	}
}

func TestResumeIsTheOnlyWayOutOfAPause(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "studio@example.com")
	if err := f.svc(f.a).Pool.Pause(t.Context(), 1, "bounces"); err != nil {
		t.Fatalf("pausing: %v", err)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if row := v.Mailboxes[0]; row.State != "Paused" || !row.Paused || !strings.Contains(row.Note, "too many of its sends bounced") {
		t.Errorf("paused row = %+v", row)
	}
	if rec := f.do(http.MethodPost, f.a, "/connections/mailboxes/1/resume", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("resume = %d %s, want 204", rec.Code, rec.Body)
	}
	f.get(f.a, "/connections", &v)
	if v.Mailboxes[0].Paused {
		t.Error("the mailbox is still paused after Resume")
	}
}

func TestRemovedMailboxLeavesThePool(t *testing.T) {
	f := newChannelsFixture(t)
	m := f.addMailbox(f.a, "studio@example.com")
	if rec := f.do(http.MethodPost, f.a, "/connections/mailboxes/1/remove", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remove = %d %s, want 204", rec.Code, rec.Body)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if len(v.Mailboxes) != 0 {
		t.Errorf("pool after removing = %+v", v.Mailboxes)
	}
	for _, path := range []string{"/connections/mailboxes/1/test", "/connections/mailboxes/1/resume",
		"/connections/mailboxes/1/remove", "/connections/mailboxes/9/test", "/connections/mailboxes/x/test"} {
		if rec := f.do(http.MethodPost, f.a, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rec.Code)
		}
	}
	if res := f.post(f.a, "/connections/mailboxes", mailboxBody(m, knownPassword)); res.OK ||
		!strings.Contains(res.Lines[0], "removed from the pool") {
		t.Errorf("adding a removed address again = %+v, want refused", res)
	}
}

// companyProblem is the field error for a mailbox at the company domain,
// copied as a literal so a change to the words fails here.
const companyProblem = "This is your company's domain. Outreach never sends from it. Use a mailbox on a separate outreach domain."

// refusedAddress returns the field error the API answered body with, failing
// t unless it answered 422.
func (f *channelsFixture) refusedAddress(id string, body map[string]any) string {
	f.t.Helper()
	rec := f.do(http.MethodPost, id, "/connections/mailboxes", body)
	var answer struct {
		Error apiError `json:"error"`
	}
	apitest.JSON(f.t, rec, &answer)
	if rec.Code != http.StatusUnprocessableEntity || answer.Error.Code != "invalid" {
		f.t.Fatalf("POST /connections/mailboxes = %d %s, want 422 invalid", rec.Code, rec.Body)
	}
	return answer.Error.Fields["address"]
}

func TestAddingAMailboxAtTheCompanyDomainAnswers422(t *testing.T) {
	f := newChannelsFixture(t)
	for _, address := range []string{"info@company.example", "news@mail.company.example"} {
		m := f.mail.AddMailbox(address, address, knownPassword)
		for _, body := range []map[string]any{mailboxBody(m, knownPassword),
			with(mailboxBody(m, knownPassword), "test_only", true)} {
			if got := f.refusedAddress(f.a, body); got != companyProblem {
				t.Errorf("address error for %s = %q, want %q", address, got, companyProblem)
			}
		}
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if len(v.Mailboxes) != 0 {
		t.Errorf("pool = %+v, want empty", v.Mailboxes)
	}
}

// The company domain is the install's: every agent's route refuses it, and
// a refusal through one agent leaves both pools as they were.
func TestEveryAgentRefusesAMailboxAtTheCompanyDomain(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "studio@example.com")
	m := f.mail.AddMailbox("info@company.example", "info@company.example", knownPassword)

	for _, id := range []string{f.a, f.b} {
		if got := f.refusedAddress(id, mailboxBody(m, knownPassword)); got != companyProblem {
			t.Errorf("agent %s: address error = %q, want the company domain's", id, got)
		}
	}
	for id, want := range map[string]int{f.a: 1, f.b: 0} {
		var v connectionsView
		f.get(id, "/connections", &v)
		if len(v.Mailboxes) != want {
			t.Errorf("agent %s pool = %+v, want %d mailboxes", id, v.Mailboxes, want)
		}
	}
}
