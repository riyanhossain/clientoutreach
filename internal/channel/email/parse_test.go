package email_test

import (
	"encoding/base64"
	"slices"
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

// Delivery reports as three providers write them, with every address and
// host moved to example domains and documentation IP ranges.
const (
	// postfixSpamReport is Postfix passing on Gmail's spam refusal. The
	// notification names the receiving server; only the diagnostic names the
	// sender's.
	postfixSpamHeader = "From: MAILER-DAEMON@mail.example.com (Mail Delivery System)\nSubject: Undelivered Mail Returned to Sender\n" +
		"Auto-Submitted: auto-replied\nMIME-Version: 1.0\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"4ABC1234.1763287200/mail.example.com\""
	postfixSpamBody = `--4ABC1234.1763287200/mail.example.com
Content-Description: Notification
Content-Type: text/plain; charset=us-ascii

<lead@example.net>: host mx.example.net[192.0.2.25] said: 550-5.7.1 likely
    unsolicited mail (in reply to end of DATA command)
--4ABC1234.1763287200/mail.example.com
Content-Description: Delivery report
Content-Type: message/delivery-status

Reporting-MTA: dns; mail.example.com
X-Postfix-Queue-ID: 4ABC1234
X-Postfix-Sender: rfc822; outreach@example.com
Arrival-Date: Mon, 16 Nov 2026 10:00:00 +0000 (UTC)

Final-Recipient: rfc822; lead@example.net
Original-Recipient: rfc822;lead@example.net
Action: failed
Status: 5.7.1
Remote-MTA: dns; mx.example.net
Diagnostic-Code: smtp; 550-5.7.1 [198.51.100.7      12] Our system has detected
    that this message is likely unsolicited mail. To reduce the amount of spam
    sent to Gmail, this message has been blocked. For more information, go to
    https://support.google.com/mail/?p=UnsolicitedMessageError
    a1b2c3d4e5f6.10 - gsmtp
--4ABC1234.1763287200/mail.example.com
Content-Description: Undelivered Message
Content-Type: message/rfc822

Message-ID: <outreach.first@example.com>
From: Example Owner <outreach@example.com>
To: lead@example.net
Subject: Quick idea
--4ABC1234.1763287200/mail.example.com--`

	// microsoftBlocklistReport is a Microsoft 365 non-delivery report for a
	// sender on a blocklist.
	microsoftBlocklistHeader = "From: Microsoft Outlook <postmaster@example.org>\nSubject: Undeliverable: Quick idea\n" +
		"Auto-Submitted: auto-replied\nMIME-Version: 1.0\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"_000_ms_\""
	microsoftBlocklistBody = `--_000_ms_
Content-Type: multipart/alternative; boundary="_002_ms_"

--_002_ms_
Content-Type: text/plain; charset="us-ascii"

Your message to lead@example.org couldn't be delivered.
--_002_ms_--
--_000_ms_
Content-Type: message/delivery-status

Reporting-MTA: dns;AM0PR01MB0001.eurprd01.prod.example.org
Received-From-MTA: dns;mail.example.com
Arrival-Date: Mon, 16 Nov 2026 10:00:00 +0000

Final-Recipient: rfc822;lead@example.org
Action: failed
Status: 5.7.1
Diagnostic-Code: smtp;550 5.7.1 Service unavailable, Client host [198.51.100.7] blocked using Spamhaus. To request removal from this list see https://www.spamhaus.org/query/ip/198.51.100.7 (AS3130). [AM0PR01MB0001.eurprd01.prod.example.org 2026-11-16T10:00:00.000Z 08DD0000000000]
--_000_ms_
Content-Type: text/rfc822-headers

Message-ID: <outreach.first@example.com>
From: Example Owner <outreach@example.com>
To: lead@example.org
Subject: Quick idea
--_000_ms_--`

	// gmailUnknownUserReport is Gmail reporting an address the receiving
	// server does not know. Its Remote-MTA names that server's own address.
	gmailUnknownUserHeader = "From: Mail Delivery Subsystem <mailer-daemon@example.com>\nSubject: Delivery Status Notification (Failure)\n" +
		"Auto-Submitted: auto-replied\nMIME-Version: 1.0\n" +
		"Content-Type: multipart/report; boundary=\"gm\"; report-type=delivery-status"
	gmailUnknownUserBody = `--gm
Content-Type: text/html; charset="UTF-8"

<html><body><h2>Address not found</h2><p>Your message wasn't delivered to <b>nobody@example.net</b>.</p></body></html>
--gm
Content-Type: message/delivery-status

Reporting-MTA: dns; mail-delivery.example.com
Received-From-MTA: dns; outreach@example.com

Final-Recipient: rfc822; nobody@example.net
Action: failed
Status: 5.1.1
Remote-MTA: dns; mx.example.net. (192.0.2.25, the server for the domain example.net.)
Diagnostic-Code: smtp; 550 5.1.1 <nobody@example.net>: Recipient address rejected: User unknown in local recipient table
--gm
Content-Type: message/rfc822

Message-ID: <outreach.first@example.com>
From: Example Owner <outreach@example.com>
To: nobody@example.net
Subject: Quick idea
--gm--`
)

func TestSpamRefusalIsMarked(t *testing.T) {
	got := fetchOne(t, postfixSpamHeader, postfixSpamBody)

	if !got.Bounce || !got.Refused || got.InReplyTo != "outreach.first@example.com" {
		t.Errorf("Bounce, Refused, InReplyTo = %v, %v, %q; want true, true, outreach.first@example.com", got.Bounce, got.Refused, got.InReplyTo)
	}
	if want := []string{"198.51.100.7"}; !slices.Equal(got.RefusedIPs, want) {
		t.Errorf("RefusedIPs = %v, want %v", got.RefusedIPs, want)
	}
}

func TestBlocklistRefusalNamesIPv4(t *testing.T) {
	got := fetchOne(t, microsoftBlocklistHeader, microsoftBlocklistBody)

	if !got.Bounce || !got.Refused {
		t.Errorf("Bounce, Refused = %v, %v; want true, true", got.Bounce, got.Refused)
	}
	if want := []string{"198.51.100.7"}; !slices.Equal(got.RefusedIPs, want) {
		t.Errorf("RefusedIPs = %v, want %v", got.RefusedIPs, want)
	}
}

func TestUnknownUserIsNotARefusal(t *testing.T) {
	got := fetchOne(t, gmailUnknownUserHeader, gmailUnknownUserBody)

	if !got.Bounce || got.Refused || got.RefusedIPs != nil {
		t.Errorf("Bounce, Refused, RefusedIPs = %v, %v, %v; want true, false, []", got.Bounce, got.Refused, got.RefusedIPs)
	}
}

// A false refusal can pause a server, so the rule is held to published wording.
func TestRefusalNeedsAPermanentSpamPolicyOrBlocklistReason(t *testing.T) {
	cases := []struct {
		name, status, diagnostic string
		want                     bool
	}{
		{"policy", "5.7.9", "smtp; 554 5.7.9 Message not accepted for policy reasons. See https://senders.yahooinc.com/error-codes", true},
		{"low reputation", "5.7.1", "smtp; 550-5.7.1 This message is likely suspicious due to the very low reputation of the sending IP address.", true},
		{"named blocklist", "5.0.0", "smtp; 554 Service unavailable; Client host [203.0.113.9] blocked using bl.spamcop.net", true},
		{"permission without a spam reason", "5.7.1", "smtp;550 5.7.1 RESOLVER.RST.AuthRequired; authentication required [Stage: CreateMessage]", false},
		{"full mailbox", "5.2.2", "smtp; 552-5.2.2 The recipient's inbox is out of storage space and inactive.", false},
		{"temporary", "4.7.0", "smtp; 421-4.7.0 [203.0.113.9] This message is suspicious due to the very low reputation of the sending IP address.", false},
		{"unknown user that says listed", "5.1.1", "smtp; 550 5.1.1 User nobody@example.net not listed in Domino Directory", false},
		{"unknown user behind a named filter", "5.1.1", "smtp; 550 5.1.1 <nobody@example.net>: Recipient address rejected: User unknown (Barracuda)", false},
		{"refusal words outside 5.7", "5.3.0", "smtp; 554 5.3.0 Attachment type blocked by the recipient's file policy", false},
		{"no status", "", "smtp; 550 5.7.1 spam", false},
		{"report over the 64 KiB cap", "5.7.1", "smtp; 550 5.7.1 spam " + strings.Repeat("x", 70<<10), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := "--r\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mail.example.com\n\n" +
				"Final-Recipient: rfc822; lead@example.net\nAction: failed\n"
			if tc.status != "" {
				report += "Status: " + tc.status + "\n"
			}
			report += "Diagnostic-Code: " + tc.diagnostic + "\n--r--"

			got := fetchOne(t, "From: mailer-daemon@example.com\nContent-Type: multipart/report; report-type=delivery-status; boundary=\"r\"", report)

			if !got.Bounce || got.Refused != tc.want {
				t.Errorf("Bounce, Refused = %v, %v; want true, %v", got.Bounce, got.Refused, tc.want)
			}
		})
	}
}

func TestMalformedReportStillBounces(t *testing.T) {
	body := "--r\nContent-Type: message/delivery-status\n\nFinal-Recipient rfc822 lead@example.net\n" +
		"Status 5.7.1 blocked using Spamhaus [198.51.100.7]\n--r--"

	got := fetchOne(t, "From: mailer-daemon@example.com\nIn-Reply-To: <outreach.first@example.com>\n"+
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"r\"", body)

	if !got.Bounce || got.Refused || got.RefusedIPs != nil || got.InReplyTo != "outreach.first@example.com" {
		t.Errorf("Bounce, Refused, RefusedIPs, InReplyTo = %v, %v, %v, %q; want true, false, [], outreach.first@example.com",
			got.Bounce, got.Refused, got.RefusedIPs, got.InReplyTo)
	}
}
