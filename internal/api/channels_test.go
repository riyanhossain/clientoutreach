package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// postsOnLinkedIn gives agent id a publisher workspace, opened by token,
// with one LinkedIn account, chooses LinkedIn, and stops it.
func (f *channelsFixture) postsOnLinkedIn(id, token string) {
	f.t.Helper()
	svc := f.svc(id)
	f.postiz.AddAccount(token, "linkedin", "Example Studio")
	if err := svc.Secrets.Set("postiz_key", token); err != nil {
		f.t.Fatalf("keeping the publisher key: %v", err)
	}
	if err := svc.Settings.SetPublishNetworks(f.t.Context(), []string{"linkedin"}); err != nil {
		f.t.Fatalf("choosing LinkedIn: %v", err)
	}
	if err := svc.Guard.StopChannel(f.t.Context(), "linkedin", "publish_failed"); err != nil {
		f.t.Fatalf("stopping LinkedIn: %v", err)
	}
}

func (f *channelsFixture) channelStatus(id, name string) string {
	f.t.Helper()
	st, err := f.svc(id).Guard.ChannelState(f.t.Context(), name)
	if err != nil {
		f.t.Fatalf("reading %s's state: %v", name, err)
	}
	return st.Status
}

func TestResumePostizLinkedInWithoutABrowser(t *testing.T) {
	f := newChannelsFixture(t)
	f.postsOnLinkedIn(f.a, knownToken) // agent A uses no browser environment

	if res := f.post(f.a, "/channels/linkedin/resume", nil); !res.OK {
		t.Errorf("resuming Postiz LinkedIn without a browser = %+v, want it resumed", res)
	}
	if got := f.channelStatus(f.a, "linkedin"); got != "ok" {
		t.Errorf("LinkedIn is %q after Resume, want ok", got)
	}
}

func TestResumeRefusesABrowserLinkedInAccountThatIsNotLive(t *testing.T) {
	f := newChannelsFixture(t)
	f.postsOnLinkedIn(f.a, knownToken) // the publisher's LinkedIn is healthy
	for _, state := range []string{"read_only", "signed_out", "stopped"} {
		f.browsers.set(f.a, fleetclient.Account{Network: "linkedin", State: state, Reason: "verification"})
		res := f.post(f.a, "/channels/linkedin/resume", nil)
		if res.OK || !strings.HasPrefix(res.Lines[0], "LinkedIn was not turned on: ") {
			t.Errorf("resuming a %s browser account = %+v, want refused", state, res)
		}
		if got := f.channelStatus(f.a, "linkedin"); got != "stopped" {
			t.Errorf("LinkedIn is %q after a refused Resume, want stopped", got)
		}
	}

	f.browsers.set(f.a, fleetclient.Account{Network: "linkedin", State: "live"})
	if res := f.post(f.a, "/channels/linkedin/resume", nil); !res.OK {
		t.Errorf("resuming a live browser account = %+v", res)
	}
}

func TestResumeEmailOnlyWhileTheMailboxAnswers(t *testing.T) {
	f := newChannelsFixture(t)
	res := f.post(f.a, "/channels/email/test", nil)
	if res.OK || !strings.HasPrefix(res.Lines[0], "Email is not set up: ") {
		t.Errorf("test with no mailbox = %+v", res)
	}
	if res := f.post(f.a, "/channels/email/resume", nil); res.OK || !strings.HasPrefix(res.Lines[0], "Email was not turned on: ") {
		t.Errorf("turning on email with no mailbox = %+v, want refused", res)
	}

	f.addMailbox(f.a, "studio@example.com")
	if res := f.post(f.a, "/channels/email/test", nil); !res.OK || res.Lines[0] != "The connection works." {
		t.Errorf("test with a mailbox = %+v", res)
	}
	if res := f.post(f.a, "/channels/email/resume", nil); !res.OK {
		t.Errorf("turning on email = %+v", res)
	}
	if got := f.channelStatus(f.a, "email"); got != "ok" {
		t.Errorf("email is %q, want ok", got)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("the test and resume sent %d messages, want none", n)
	}
}

func TestGrowAudienceCannotTurnEmailOn(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "studio@example.com")
	f.set(f.a, "bot_goal", "grow_audience")
	if res := f.post(f.a, "/channels/email/resume", nil); res.OK || !strings.Contains(res.Lines[0], "grow an audience") {
		t.Errorf("turning on email for an audience agent = %+v, want refused", res)
	}
}

func TestResumeUnknownChannelIs404(t *testing.T) {
	f := newChannelsFixture(t)
	if rec := f.do(http.MethodPost, f.a, "/channels/myspace/resume", nil); rec.Code != http.StatusNotFound {
		t.Errorf("resuming an unknown channel = %d, want 404", rec.Code)
	}
}

// unresolvedSend stores a first contact to a new lead whose send began
// five minutes ago and has an unknown outcome.
func (f *channelsFixture) unresolvedSend(id string, i int) (ledgerID, messageID int64) {
	f.t.Helper()
	ctx, svc := f.t.Context(), f.svc(id)
	l, _, err := svc.Leads.Upsert(ctx, leads.NewLead{Kind: "business", Name: fmt.Sprintf("Example Dental %d", i),
		Website: fmt.Sprintf("https://dental%d.example.com", i), Country: "US", Segment: "A", Source: "manual",
		SourceRef: fmt.Sprintf("dental%d.example.com", i)})
	if err != nil {
		f.t.Fatalf("adding a lead: %v", err)
	}
	messageID, err = svc.Messages.Insert(ctx, message.Message{LeadID: l.ID, Channel: "email", Direction: "out",
		StepNo: 1, To: "owner@dental.example.com", From: "outreach@example.com", Subject: "Your booking page",
		Body: "Hello", Status: message.StatusSending})
	if err != nil {
		f.t.Fatalf("storing a message: %v", err)
	}
	res, err := svc.DB.ExecContext(ctx, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at,
		external_id, fail_reason) VALUES (?, 'email', 'first_contact', 'owner@dental.example.com', ?, '', '')`, messageID, store.Ms(t0.Add(-5*time.Minute)))
	if err != nil {
		f.t.Fatalf("beginning a send: %v", err)
	}
	ledgerID, _ = res.LastInsertId()
	return ledgerID, messageID
}

func TestResolveUnresolvedAsSentAndAsNotSent(t *testing.T) {
	f := newChannelsFixture(t)
	sentID, sentMsg := f.unresolvedSend(f.a, 0)
	notSentID, notSentMsg := f.unresolvedSend(f.a, 1)
	var v channelsView
	f.get(f.a, "/channels", &v)
	if len(v.Unresolved) != 2 || v.Unresolved[0].Kind != "email" || v.Unresolved[0].Lead != "Example Dental 0" ||
		v.Unresolved[0].Subject != "Your booking page" || v.Unresolved[0].At != "11:39" {
		t.Fatalf("unresolved = %+v", v.Unresolved)
	}

	for path, id := range map[string]int64{"sent": sentID, "not-sent": notSentID} {
		if rec := f.do(http.MethodPost, f.a, fmt.Sprintf("/channels/unresolved/%d/%s", id, path), nil); rec.Code != http.StatusNoContent {
			t.Fatalf("POST %s = %d %s, want 204", path, rec.Code, rec.Body)
		}
	}
	svc := f.svc(f.a)
	if m, _ := svc.Messages.Get(t.Context(), sentMsg); m.Status != message.StatusSent {
		t.Errorf("the message said to be sent is %q", m.Status)
	}
	if m, _ := svc.Messages.Get(t.Context(), notSentMsg); m.Status != message.StatusScheduled {
		t.Errorf("the message said not to be sent is %q, want scheduled", m.Status)
	}
	if left, err := svc.Guard.Unresolved(t.Context()); err != nil || len(left) != 0 {
		t.Errorf("unresolved after both answers: %+v, %v", left, err)
	}
	for _, path := range []string{"/channels/unresolved/99/sent", "/channels/unresolved/x/not-sent",
		fmt.Sprintf("/channels/unresolved/%d/sent", sentID)} {
		if rec := f.do(http.MethodPost, f.a, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestChannelsDescribesEachChannel(t *testing.T) {
	f := newChannelsFixture(t)
	f.postsOnLinkedIn(f.a, knownToken)
	f.browsers.set(f.a, fleetclient.Account{Network: "linkedin", State: "live", Shared: true})
	if err := f.svc(f.a).Guard.StopChannel(t.Context(), "email", "Too many bounces today"); err != nil {
		t.Fatalf("stopping email: %v", err)
	}
	var v channelsView
	f.get(f.a, "/channels", &v)
	if v.Email.Status != "stopped" || v.Email.Reason != "Too many bounces today" || v.Email.LastSuccess != "Never" {
		t.Errorf("email = %+v", v.Email)
	}
	if len(v.BrowserChannels) != 1 {
		t.Fatalf("browser channels = %+v, want LinkedIn", v.BrowserChannels)
	}
	bc := v.BrowserChannels[0]
	if bc.HeadPill != "Account: Live" || !bc.CanTurnOn || !bc.Shared || len(bc.Actions) != 3 {
		t.Errorf("LinkedIn browser = %+v", bc)
	}
	if !v.ShowSocial || len(v.Networks) != 1 || v.Networks[0].Pill != "Stopped" || !v.Networks[0].CanResume ||
		!strings.HasPrefix(v.Networks[0].Note, "A post failed on LinkedIn.") {
		t.Errorf("networks = %+v", v.Networks)
	}
	if len(v.Days) != 14 || v.Days[13] != 10 || len(v.Bounces) != 14 {
		t.Errorf("days = %v, bounces = %v; want 14 ending today, the 10th", v.Days, v.Bounces)
	}
}
