package sequence_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

// testAddress is the owner's own address, which belongs to no lead.
const testAddress = "inbox-check@example.net"

// outcomes returns, in order, the type and reason of each preflight test
// step the action log holds: its intent, a block, and its outcome.
func (e *env) outcomes(t *testing.T) []string {
	t.Helper()
	entries, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.PreflightTestSent,
		actionlog.SendBlocked, actionlog.SendSucceeded, actionlog.SendFailed}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	slices.Reverse(entries) // List gives newest first
	var got []string
	for _, a := range entries {
		if a.Type == actionlog.PreflightTestSent || a.Detail["action"] == "preflight_test" {
			got = append(got, a.Type+" "+a.Reason)
		}
	}
	return got
}

func TestPreflightTestGoesThroughTheGuard(t *testing.T) {
	t.Run("sent", func(t *testing.T) {
		e := newEnv(t)
		second := e.newMailbox(t, "second@example.org")

		if err := e.runner.SendPreflightTest(t.Context(), second, testAddress); err != nil {
			t.Fatalf("SendPreflightTest: %v", err)
		}

		sent := e.mail.Sent()
		if len(sent) != 1 || sent[0].From != "second@example.org" || !slices.Equal(sent[0].To, []string{testAddress}) {
			t.Fatalf("the server received %+v, want one message from mailbox 2 to %s", sent, testAddress)
		}
		want := []string{"preflight.test_sent ", "send.succeeded "}
		if got := e.outcomes(t); !slices.Equal(got, want) {
			t.Errorf("recorded %q, want %q", got, want)
		}
		var ledgerRows int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM send_ledger`).Scan(&ledgerRows); err != nil || ledgerRows != 0 {
			t.Errorf("the ledger has %d rows (%v), want none: a test reaches no lead", ledgerRows, err)
		}
	})
	t.Run("refused to a lead", func(t *testing.T) {
		e := newEnv(t)
		e.lead(t, "smile")

		if err := e.runner.SendPreflightTest(t.Context(), 1, addressOf("smile")); err == nil {
			t.Error("SendPreflightTest to a lead's address succeeded, want an error")
		}

		if n := len(e.mail.Sent()); n != 0 {
			t.Errorf("the server received %d messages, want 0", n)
		}
		if got, want := e.outcomes(t), []string{"send.blocked preflight_to_lead"}; !slices.Equal(got, want) {
			t.Errorf("recorded %q, want %q", got, want)
		}
	})
}

func TestPreflightTestOutcomeIsRecorded(t *testing.T) {
	t.Run("not sent", func(t *testing.T) {
		e := newEnv(t)
		e.mail.RejectRecipient()

		if err := e.runner.SendPreflightTest(t.Context(), 1, testAddress); err == nil {
			t.Error("SendPreflightTest the server refused succeeded, want an error")
		}

		got := e.outcomes(t)
		if len(got) != 2 || got[0] != "preflight.test_sent " || !strings.HasPrefix(got[1], "send.failed ") {
			t.Errorf("recorded %q, want the intent then send.failed", got)
		}
	})
	t.Run("outcome unknown", func(t *testing.T) {
		e := newEnv(t)
		e.mail.DropAfterData()

		if err := e.runner.SendPreflightTest(t.Context(), 1, testAddress); err == nil {
			t.Error("SendPreflightTest whose outcome is unknown succeeded, want an error")
		}

		// It may have arrived: only the owner can tell, on screen.
		if got, want := e.outcomes(t), []string{"preflight.test_sent "}; !slices.Equal(got, want) {
			t.Errorf("recorded %q, want %q", got, want)
		}
	})
}
