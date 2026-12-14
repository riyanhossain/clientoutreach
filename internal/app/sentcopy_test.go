package app

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

func TestACopyFailureRaisesOneAlertADayForItsMailbox(t *testing.T) {
	srv := emailtest.NewServers(t)
	o := testOptions(clock.NewFake(t0))
	o.Email = &srv.Config
	a, err := Build(t.Context(), testConfig(t), o)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	svc := a.Services()
	m := srv.AddMailbox("agent@example.org", "agent-login@example.org", "agent-password")
	id, err := svc.Pool.Add(t.Context(), pool.Mailbox{Way: "other", Address: m.Address, Login: m.Login,
		IMAPAddr: m.IMAPAddr, SMTPAddr: m.SMTPAddr})
	if err != nil {
		t.Fatalf("adding the mailbox: %v", err)
	}
	if err := svc.Secrets.Set(secrets.Name("mailbox:"+m.Address), m.AppPassword); err != nil {
		t.Fatalf("keeping the mailbox's password: %v", err)
	}

	for range 2 {
		srv.RefuseAppend()
		o := channel.Outbound{MailboxID: id, To: "lead@example.com", Subject: "Hello", Body: "A short note."}
		if _, err := svc.Mailbox.Send(t.Context(), o); err != nil {
			t.Fatalf("Send: %v, want the send to succeed without its copy", err)
		}
	}

	alerts, err := svc.Notifier.List(t.Context(), false)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	var copies []notify.Alert
	for _, al := range alerts {
		if strings.Contains(al.Title, "Sent folder") {
			copies = append(copies, al)
		}
	}
	if len(copies) != 1 {
		t.Fatalf("raised %d Sent-copy alerts, want 1: %+v", len(copies), copies)
	}
	al := copies[0]
	if al.Kind != notify.KindNeedsReview || !strings.Contains(al.Title, "agent@example.org") {
		t.Errorf("alert = %s %q, want needs_review naming agent@example.org", al.Kind, al.Title)
	}
	if text := al.Title + al.Body; strings.Contains(text, "lead@example.com") || strings.Contains(text, "Hello") {
		t.Errorf("alert %q / %q holds the recipient or the subject", al.Title, al.Body)
	}
}
