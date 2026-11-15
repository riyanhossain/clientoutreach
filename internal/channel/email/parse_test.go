package email_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

// fetchOne delivers a message to the alias and returns what Fetch makes of it.
func fetchOne(t *testing.T, header, body string) channel.Inbound {
	t.Helper()
	srv := emailtest.NewServers(t)
	srv.Deliver(mailAt(t0, "To: outreach@example.com\nMessage-ID: <m@example.com>\n"+header, body))
	got := fetch(t, srv.Config, t0.Add(-time.Hour))
	if len(got) != 1 {
		t.Fatalf("Fetch returned %d messages, want 1", len(got))
	}
	return got[0]
}

const deliveryReport = `--report
Content-Type: text/plain; charset=utf-8

Your message wasn't delivered to nobody@example.com because the address couldn't be found.
--report
Content-Type: message/delivery-status

Reporting-MTA: dns; mx.example.com

Final-Recipient: rfc822; nobody@example.com
Action: failed
Status: 5.1.1
--report
Content-Type: message/rfc822

Message-ID: <outreach.first@example.com>
From: Example Owner <outreach@example.com>
To: nobody@example.com
Subject: Quick idea

Hello.
--report--`

func TestParseBounceAndAutoReply(t *testing.T) {
	cases := []struct {
		name, header, body        string
		bounce, autoReply         bool
		inReplyTo, bodyStartsWith string
	}{
		{
			name: "delivery report",
			header: "From: Mail Delivery Subsystem <mailer-daemon@example.com>\nSubject: Delivery Status Notification (Failure)\n" +
				"Auto-Submitted: auto-replied\nMIME-Version: 1.0\nContent-Type: multipart/report; report-type=delivery-status; boundary=\"report\"",
			body:   deliveryReport,
			bounce: true, autoReply: true,
			inReplyTo: "outreach.first@example.com", bodyStartsWith: "Your message wasn't delivered",
		},
		{
			name: "delivery report quoting only the headers",
			header: "From: mailer-daemon@example.com\nSubject: Undeliverable\n" +
				"Content-Type: multipart/report; report-type=delivery-status; boundary=\"r\"",
			body: "--r\nContent-Type: text/plain\n\nDelivery failed.\n--r\nContent-Type: message/delivery-status\n\nAction: failed\n" +
				"--r\nContent-Type: text/rfc822-headers\n\nMessage-ID: <outreach.first@example.com>\nSubject: Quick idea\n--r--",
			bounce:    true,
			inReplyTo: "outreach.first@example.com", bodyStartsWith: "Delivery failed.",
		},
		{
			name: "out of office",
			header: "From: lead@example.com\nIn-Reply-To: <outreach.first@example.com>\nSubject: Automatic reply: Quick idea\n" +
				"Auto-Submitted: auto-replied",
			body:      "I'm away until Monday.",
			autoReply: true,
			inReplyTo: "outreach.first@example.com", bodyStartsWith: "I'm away",
		},
		{
			name: "ordinary reply",
			header: "From: lead@example.com\nIn-Reply-To: <outreach.first@example.com>\nSubject: Re: Quick idea\n" +
				"Auto-Submitted: no",
			body:      "Yes, let's talk.",
			inReplyTo: "outreach.first@example.com", bodyStartsWith: "Yes, let's talk.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := fetchOne(t, tc.header, tc.body)

			if got.Bounce != tc.bounce || got.AutoReply != tc.autoReply {
				t.Errorf("Bounce, AutoReply = %v, %v; want %v, %v", got.Bounce, got.AutoReply, tc.bounce, tc.autoReply)
			}
			if got.InReplyTo != tc.inReplyTo {
				t.Errorf("InReplyTo = %q, want %q", got.InReplyTo, tc.inReplyTo)
			}
			if !strings.HasPrefix(got.Body, tc.bodyStartsWith) {
				t.Errorf("Body = %q, want it to start with %q", got.Body, tc.bodyStartsWith)
			}
		})
	}
}

func TestParseAutoReplyHeaders(t *testing.T) {
	cases := []struct {
		header string
		want   bool
	}{
		{"Auto-Submitted: auto-generated", true},
		{"Auto-Submitted: No", false},
		{"Precedence: bulk", true},
		{"Precedence: auto_reply", true},
		{"Precedence: list", false},
		{"X-Autoreply: yes", true},
		{"X-Mailer: Example", false},
	}
	for _, tc := range cases {
		t.Run(tc.header, func(t *testing.T) {
			got := fetchOne(t, "From: lead@example.com\n"+tc.header, "Hi.")

			if got.AutoReply != tc.want {
				t.Errorf("AutoReply = %v, want %v", got.AutoReply, tc.want)
			}
		})
	}
}

func TestParseBounceFromMailerDaemonOrPostmaster(t *testing.T) {
	for _, from := range []string{"MAILER-DAEMON@example.com", "Postmaster <postmaster@example.com>"} {
		t.Run(from, func(t *testing.T) {
			got := fetchOne(t, "From: "+from+"\nIn-Reply-To: <outreach.first@example.com>\nSubject: Undeliverable", "Delivery failed.")

			if !got.Bounce || got.InReplyTo != "outreach.first@example.com" {
				t.Errorf("Bounce = %v, InReplyTo = %q; want true, outreach.first@example.com", got.Bounce, got.InReplyTo)
			}
		})
	}
}

func TestParseBounceWithUnreadableReportKeepsItsOwnInReplyTo(t *testing.T) {
	body := "--r\nContent-Type: message/delivery-status\n\nAction: failed\n" +
		"--r\nContent-Type: text/rfc822-headers\n\nthis line is not a header\n--r--"

	got := fetchOne(t, "From: mailer-daemon@example.com\nIn-Reply-To: <outreach.first@example.com>\n"+
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"r\"", body)

	if !got.Bounce || got.InReplyTo != "outreach.first@example.com" {
		t.Errorf("Bounce = %v, InReplyTo = %q; want true, outreach.first@example.com", got.Bounce, got.InReplyTo)
	}
}

func TestParseBody(t *testing.T) {
	cases := []struct {
		name, header, body, want string
	}{
		{"plain text without a content type", "", "Hello.\n", "Hello."},
		{
			"plain text over html",
			"Content-Type: multipart/alternative; boundary=\"alt\"",
			"--alt\nContent-Type: text/plain; charset=utf-8\n\nPlain words.\n--alt\nContent-Type: text/html; charset=utf-8\n\n<p>HTML words.</p>\n--alt--",
			"Plain words.",
		},
		{
			"html without tags when there is no plain text",
			"Content-Type: text/html; charset=utf-8",
			"<html><body><p>Yes, <b>let&#39;s</b> talk &amp; plan.</p></body></html>",
			"Yes, let's talk & plan.",
		},
		{
			"legacy charset",
			"Content-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable",
			"Caf=E9 au lait",
			"Café au lait",
		},
		{
			"base64",
			"Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: base64",
			base64.StdEncoding.EncodeToString([]byte("Grüße aus Köln")),
			"Grüße aus Köln",
		},
		{
			"several text parts",
			"Content-Type: multipart/mixed; boundary=\"mix\"",
			"--mix\nContent-Type: text/plain\n\nPart one.\n--mix\nContent-Type: image/png\n\nPNG\n--mix\nContent-Type: text/plain\n\nPart two.\n--mix--",
			"Part one.\nPart two.",
		},
		{
			"multipart cut short",
			"Content-Type: multipart/mixed; boundary=\"cut\"",
			"--cut\nContent-Type: text/plain\n\nStill readable.\n--cut\nContent-Type: text/plain\nContent-Transfer-Encoding: base64\n\n!!!",
			"Still readable.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := fetchOne(t, "From: lead@example.com\nMIME-Version: 1.0\n"+tc.header, tc.body)

			if got.Body != tc.want {
				t.Errorf("Body = %q, want %q", got.Body, tc.want)
			}
		})
	}
}

func TestParseBodyIsCutAt20000Characters(t *testing.T) {
	got := fetchOne(t, "From: lead@example.com\nContent-Type: text/plain; charset=utf-8", strings.Repeat("é", 25000))

	if n := utf8.RuneCountInString(got.Body); n != 20000 {
		t.Errorf("Body has %d characters, want 20000", n)
	}
}
