package email_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// copyFailures records the mailbox ids OnSentCopyFailed is told of.
type copyFailures struct {
	mu  sync.Mutex
	ids []int64
}

func (f *copyFailures) record(_ context.Context, id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, id)
}

func (f *copyFailures) got() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ids)
}

// copyChannel returns the channel over a pool whose mailbox 1, added the
// given way, is mailbox; it reports failed copies to the returned record.
func copyChannel(t *testing.T, srv *emailtest.Servers, way string, mailbox email.Config) (*email.Channel, *copyFailures) {
	t.Helper()
	failures := &copyFailures{}
	cfg := srv.Config
	cfg.Clock = clock.NewFake(t0)
	cfg.OnSentCopyFailed = failures.record
	return email.New(withPoolWay(t, way, cfg, mailbox)), failures
}

// sendFromMailbox1 sends the first contact from mailbox 1 and returns its
// Message-ID.
func sendFromMailbox1(t *testing.T, ch *email.Channel) string {
	t.Helper()
	o := firstContact()
	o.MailboxID = 1
	id, err := ch.Send(t.Context(), o)
	if err != nil || id == "" {
		t.Fatalf("Send = %q, %v; want a Message-ID and no error", id, err)
	}
	return id
}

// assertNotCopiedButSentOnce checks that the server received the message
// exactly once and that nothing was saved to the Sent folder.
func assertNotCopiedButSentOnce(t *testing.T, srv *emailtest.Servers) {
	t.Helper()
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want exactly 1", n)
	}
	if got := srv.SentFolder(srv.Config.Address); len(got) != 0 {
		t.Errorf("Sent folder holds %d messages, want none", len(got))
	}
}

func TestASendFromAnOwnServerMailboxIsCopiedToSent(t *testing.T) {
	for _, way := range []string{"own_server", "other"} {
		t.Run(way, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			ch, failures := copyChannel(t, srv, way, srv.Config)

			sendFromMailbox1(t, ch)

			sent, copies := srv.Sent(), srv.SentFolder(srv.Config.Address)
			if len(sent) != 1 || len(copies) != 1 {
				t.Fatalf("server received %d messages and Sent holds %d, want 1 and 1", len(sent), len(copies))
			}
			if copies[0].Data != sent[0].Data {
				t.Errorf("Sent folder holds\n%q\nwant the bytes the SMTP server received\n%q", copies[0].Data, sent[0].Data)
			}
			if !copies[0].Seen {
				t.Error("the copy in Sent is not marked seen")
			}
			if got := failures.got(); len(got) != 0 {
				t.Errorf("OnSentCopyFailed was told of %v, want nothing", got)
			}
		})
	}
}

func TestASendFromAGmailMailboxIsNotCopied(t *testing.T) {
	srv := emailtest.NewServers(t)
	ch, _ := copyChannel(t, srv, "gmail", srv.Config)

	sendFromMailbox1(t, ch)

	assertNotCopiedButSentOnce(t, srv)
}

func TestVersion1sFileMailboxIsNotCopied(t *testing.T) {
	srv := emailtest.NewServers(t)

	if _, err := email.New(srv.Config).Send(t.Context(), firstContact()); err != nil {
		t.Fatalf("Send: %v", err)
	}

	assertNotCopiedButSentOnce(t, srv)
}

func TestAFailedOrUnknownSubmitIsNotCopied(t *testing.T) {
	for name, fail := range map[string]func(*emailtest.Servers){
		"a refused recipient":              (*emailtest.Servers).RejectRecipient,
		"a connection lost after the data": (*emailtest.Servers).DropAfterData,
	} {
		t.Run(name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			ch, failures := copyChannel(t, srv, "own_server", srv.Config)
			fail(srv)
			o := firstContact()
			o.MailboxID = 1

			if _, err := ch.Send(t.Context(), o); err == nil {
				t.Fatal("Send succeeded, want the submit's error")
			}

			if got := srv.SentFolder(srv.Config.Address); len(got) != 0 {
				t.Errorf("Sent folder holds %d messages, want none", len(got))
			}
			if got := failures.got(); len(got) != 0 {
				t.Errorf("OnSentCopyFailed was told of %v, want nothing: no copy was tried", got)
			}
		})
	}
}

func TestARefusedCopyLeavesTheSendSucceeded(t *testing.T) {
	srv := emailtest.NewServers(t)
	ch, failures := copyChannel(t, srv, "own_server", srv.Config)
	srv.RefuseAppend()

	id := sendFromMailbox1(t, ch)

	_, m := onlySent(t, srv)
	if got := m.Header.Get("Message-ID"); got != "<"+id+">" {
		t.Errorf("Send returned %q, but the message went out as %q", id, got)
	}
	if got := failures.got(); !slices.Equal(got, []int64{1}) {
		t.Errorf("OnSentCopyFailed was told of %v, want mailbox 1 once", got)
	}
	assertNotCopiedButSentOnce(t, srv)
}

func TestACopyWithNoSentFolderIsReportedNotRetried(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.UnmarkSent("Sent Items")
	ch, failures := copyChannel(t, srv, "own_server", srv.Config)

	sendFromMailbox1(t, ch)

	if got := failures.got(); !slices.Equal(got, []int64{1}) {
		t.Errorf("OnSentCopyFailed was told of %v, want mailbox 1 once", got)
	}
	assertNotCopiedButSentOnce(t, srv)
}

func TestASlowCopyGivesUpAfterItsDeadline(t *testing.T) {
	srv := emailtest.NewServers(t)
	slow := srv.Config
	slow.IMAPAddr = silentListener(t)
	ch, failures := copyChannel(t, srv, "own_server", slow)

	start := time.Now()
	sendFromMailbox1(t, ch)
	took := time.Since(start)

	if took < 15*time.Second || took > 25*time.Second {
		t.Errorf("Send took %v, want it to give up on the copy after its own 15 s", took)
	}
	if got := failures.got(); !slices.Equal(got, []int64{1}) {
		t.Errorf("OnSentCopyFailed was told of %v, want mailbox 1 once", got)
	}
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want exactly 1", n)
	}
}

// The fake marks its sent mail, "[Gmail]/Sent Mail", \Sent, and holds no
// folder named Sent.
func TestTheCopyGoesToTheFolderMarkedSentWhateverItsName(t *testing.T) {
	srv := emailtest.NewServers(t)
	ch, _ := copyChannel(t, srv, "own_server", srv.Config)

	sendFromMailbox1(t, ch)

	if got := srv.SentFolder(srv.Config.Address); len(got) != 1 {
		t.Errorf("the folder marked \\Sent holds %d messages, want 1", len(got))
	}
}

func TestWithNoMarkedFolderTheCopyGoesToSent(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.UnmarkSent("Sent")
	ch, failures := copyChannel(t, srv, "own_server", srv.Config)

	sendFromMailbox1(t, ch)

	if got := srv.SentFolder(srv.Config.Address); len(got) != 1 {
		t.Errorf("the folder named Sent holds %d messages, want 1", len(got))
	}
	if got := failures.got(); len(got) != 0 {
		t.Errorf("OnSentCopyFailed was told of %v, want nothing", got)
	}
}

func TestASentCopyIsNotReadAsTheOwnersAnswer(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.Clock = clock.NewFake(t0)
	cfg.IsBotThread = func(context.Context, []string) bool { return true }
	ch := email.New(withPoolWay(t, "own_server", cfg, srv.Config))
	sendFromMailbox1(t, ch)
	if n := len(srv.SentFolder(srv.Config.Address)); n != 1 {
		t.Fatalf("Sent folder holds %d messages, want the copy", n)
	}

	got := fetchMailbox1(t, ch, t0.Add(-time.Hour))

	for _, in := range got {
		if in.FromOwner {
			t.Errorf("fetch returned %q as the owner's answer, want the copy skipped", in.ExternalID)
		}
	}
}
