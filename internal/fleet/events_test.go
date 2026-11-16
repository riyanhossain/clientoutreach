package fleet_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestRecordEventStoresKindSlotAndDetail(t *testing.T) {
	s, _ := newStore(t)

	if err := s.RecordEvent(t.Context(), "instance.unreachable", 4, map[string]any{"failures": 3}); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}
	if err := s.RecordEvent(t.Context(), "bot.stopped", 0, nil); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}

	got := events(t, s)
	if len(got) != 2 {
		t.Fatalf("events = %+v, want 2", got)
	}
	if e := got[0]; e.kind != "instance.unreachable" || e.slot == nil || *e.slot != 4 || e.detail != `{"failures":3}` {
		t.Errorf("first event = %s slot %v %s, want instance.unreachable for slot 4 with its detail", e.kind, e.slot, e.detail)
	}
	if e := got[1]; e.slot != nil || e.detail != "{}" {
		t.Errorf("second event slot = %v, detail = %s; want slot 0 stored as NULL and no detail as {}", e.slot, e.detail)
	}
}

func TestEventsNeverContainAddresses(t *testing.T) {
	s, clk := newStore(t)
	ctx := t.Context()
	const leadName = "Example Dental"

	// Every store method that records an event, fed addresses and a lead's name.
	saveBot(t, s, botIn(1))
	saveBot(t, s, botIn(2))
	for _, e := range []fleetclient.Suppression{
		{Slot: 1, Kind: "email", Value: "stop@example.com", Reason: "stop"},
		{Slot: 1, Kind: "domain", Value: "example.net", Reason: "stop"},
	} {
		if _, err := s.Suppress(ctx, e); err != nil {
			t.Fatalf("Suppress: %v", err)
		}
	}
	claim(t, s, fleetclient.Claim{Slot: 2, Email: "info@example.org", Domain: "example.org", At: clk.Now()})
	claim(t, s, fleetclient.Claim{Slot: 1, Email: "info@example.org", Domain: "example.org", At: clk.Now()})
	for _, r := range []fleetclient.CheckRequest{
		{Slot: 1, To: "stop@example.com", Name: leadName},
		{Slot: 1, To: "sales@example.net", Name: leadName},
		{Slot: 1, To: "owner@example.org", Domain: "example.org", Name: leadName},
	} {
		if res, err := s.Check(ctx, r); err != nil || res.Allowed {
			t.Fatalf("Check = %+v, %v, want a refusal", res, err)
		}
	}
	if err := s.ArchiveBot(ctx, 2); err != nil {
		t.Fatalf("ArchiveBot: %v", err)
	}

	kinds := map[string]bool{}
	for _, e := range events(t, s) {
		kinds[e.kind] = true
		for _, leak := range []string{"@", "example.com", "example.net", "example.org", leadName} {
			if strings.Contains(e.detail, leak) {
				t.Errorf("%s event detail %s contains %q", e.kind, e.detail, leak)
			}
		}
	}
	for _, k := range []string{"bot.created", "suppression.added", "contact.claimed", "send.refused", "bot.archived"} {
		if !kinds[k] {
			t.Errorf("no %s event was recorded, so it was not checked", k)
		}
	}
}
