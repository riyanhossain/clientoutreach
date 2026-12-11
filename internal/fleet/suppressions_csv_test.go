package fleet_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestWriteSuppressionsCSVHoldsEveryEntry(t *testing.T) {
	s, clk := newStore(t)
	for _, e := range []fleetclient.Suppression{
		{AgentID: agent(1), Kind: "email", Value: "Owner@Example.com", Reason: "unsubscribe"},
		{AgentID: agent(2), Kind: "domain", Value: "example.org", Reason: "complaint"},
		{AgentID: agent(1), Kind: "handle", Value: "@=cmd", Reason: "stop"},
	} {
		if _, err := s.Suppress(t.Context(), e); err != nil {
			t.Fatalf("Suppress: %v", err)
		}
		clk.Advance(time.Hour)
	}

	var b bytes.Buffer
	if err := s.WriteSuppressionsCSV(t.Context(), &b); err != nil {
		t.Fatalf("WriteSuppressionsCSV: %v", err)
	}

	// A value a spreadsheet would read as a formula is written as text.
	want := "kind,value,reason,added_at\n" +
		"email,owner@example.com,unsubscribe,2026-11-16T09:00:00Z\n" +
		"domain,example.org,complaint,2026-11-16T10:00:00Z\n" +
		"handle,'=cmd,stop,2026-11-16T11:00:00Z\n"
	if b.String() != want {
		t.Errorf("CSV is\n%s\nwant\n%s", b.String(), want)
	}
}
