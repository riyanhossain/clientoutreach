package emailtest_test

import (
	"strconv"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

func send(t *testing.T, srv *emailtest.Servers) error {
	t.Helper()
	_, err := email.New(srv.Config).Send(t.Context(), channel.Outbound{To: "lead@example.com", Subject: "Hi", Body: "Hello."})
	return err
}

// A test that ends straight after NewServers stops the servers while they
// are still starting; under -race, that once caught the IMAP server's
// shutdown racing its start.
func TestServersStartAndStopImmediately(t *testing.T) {
	for i := range 50 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			emailtest.NewServers(t)
		})
	}
}

func TestRejectRecipientAppliesToTheNextSendOnly(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.RejectRecipient()

	first, second := send(t, srv), send(t, srv)

	if first == nil || second != nil {
		t.Errorf("sends returned %v, then %v; want a refusal, then success", first, second)
	}
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want 1", n)
	}
}

func TestDropAfterDataAppliesToTheNextSendOnly(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DropAfterData()

	first, second := send(t, srv), send(t, srv)

	if first == nil || second != nil {
		t.Errorf("sends returned %v, then %v; want a dropped connection, then success", first, second)
	}
	if n := len(srv.Sent()); n != 2 {
		t.Errorf("server received %d messages, want 2: the dropped one arrived too", n)
	}
}
