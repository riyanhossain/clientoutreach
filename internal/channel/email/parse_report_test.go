package email_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

const reportHeader = "From: Mail Delivery Subsystem <mailer-daemon@example.com>\nSubject: Delivery Status Notification\n" +
	"Content-Type: multipart/report; report-type=delivery-status; boundary=\"r\""

// reportWith is a delivery report with one recipient group per action.
func reportWith(actions ...string) string {
	body := "--r\nContent-Type: text/plain\n\nA notice about your message.\n" +
		"--r\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mail.example.com\n"
	for _, a := range actions {
		body += "\nFinal-Recipient: rfc822; lead@example.net\nAction: " + a + "\nStatus: 4.4.7\n"
	}
	return body + "--r\nContent-Type: text/rfc822-headers\n\nMessage-ID: <outreach.first@example.com>\n--r--"
}

func TestADelayedReportIsNotABounce(t *testing.T) {
	for _, action := range []string{"delayed", "Delayed", "delivered", "relayed", "expanded"} {
		t.Run(action, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			srv.Deliver(mailAt(t0, "To: outreach@example.com\nMessage-ID: <m@example.com>\n"+reportHeader, reportWith(action)))

			if got := fetch(t, srv.Config, t0.Add(-time.Hour)); len(got) != 0 {
				t.Errorf("Fetch = %+v, want the report dropped: it is neither a bounce nor a reply", got)
			}
		})
	}
}

func TestAFailedReportIsABounce(t *testing.T) {
	got := fetchOne(t, reportHeader, reportWith("delayed", "failed"))

	if !got.Bounce || got.InReplyTo != "outreach.first@example.com" {
		t.Errorf("Bounce, InReplyTo = %v, %q; want true, outreach.first@example.com", got.Bounce, got.InReplyTo)
	}
}

func TestAMailSystemMessageWithNoReportIsStillABounce(t *testing.T) {
	got := fetchOne(t, "From: MAILER-DAEMON@example.com\nSubject: Undeliverable\nIn-Reply-To: <outreach.first@example.com>",
		"Your message could not be delivered to lead@example.net.")

	if !got.Bounce {
		t.Errorf("Bounce = false, want true")
	}
}
