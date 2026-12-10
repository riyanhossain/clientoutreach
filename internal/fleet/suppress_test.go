package fleet_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// suppressions returns every "kind value" on the shared list, in id order.
func suppressions(t *testing.T, s *fleet.Store) []string {
	t.Helper()
	rows, err := fleet.DB(s).QueryContext(t.Context(), `SELECT kind || ' ' || value FROM suppressions ORDER BY id`)
	if err != nil {
		t.Fatalf("reading suppressions: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scanning a suppression: %v", err)
		}
		got = append(got, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading suppressions: %v", err)
	}
	return got
}

func TestSuppressIsIdempotentAndNormalises(t *testing.T) {
	s, _ := newStore(t)

	steps := []struct {
		e         fleetclient.Suppression
		wantAdded bool
	}{
		{fleetclient.Suppression{AgentID: agent(2), Kind: "email", Value: " Info@Example.COM ", Reason: "stop"}, true},
		{fleetclient.Suppression{AgentID: agent(3), Kind: "email", Value: "info@example.com", Reason: "bounce"}, false},
		{fleetclient.Suppression{AgentID: agent(2), Kind: "domain", Value: "https://www.Example.org/contact", Reason: "stop"}, true},
		{fleetclient.Suppression{AgentID: agent(1), Kind: "domain", Value: "example.org", Reason: "stop"}, false},
	}
	for _, st := range steps {
		added, err := s.Suppress(t.Context(), st.e)
		if err != nil || added != st.wantAdded {
			t.Errorf("Suppress(%+v) = %v, %v, want %v, nil", st.e, added, err, st.wantAdded)
		}
	}

	if got, want := suppressions(t, s), []string{"email info@example.com", "domain example.org"}; !slices.Equal(got, want) {
		t.Errorf("suppressions = %q, want %q", got, want)
	}
	got := events(t, s)
	if len(got) != 2 {
		t.Fatalf("events = %+v, want one suppression.added per new entry", got)
	}
	for i, kind := range []string{"email", "domain"} {
		e := got[i]
		if e.kind != "suppression.added" || e.agentID == nil || *e.agentID != agent(2) || e.detail != `{"kind":"`+kind+`"}` {
			t.Errorf("event %d = %s agent %v %s, want suppression.added by agent 2 naming only the kind %s", i, e.kind, e.agentID, e.detail, kind)
		}
	}
}

func TestFreeMailDomainIsRefused(t *testing.T) {
	s, _ := newStore(t)

	added, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: agent(1), Kind: "domain", Value: "Gmail.com", Reason: "stop"})
	if !errors.Is(err, fleet.ErrFreeMailDomain) || added {
		t.Errorf("Suppress(gmail.com) = %v, %v, want ErrFreeMailDomain", added, err)
	}

	// An address at a free-mail provider is one person, and may be suppressed.
	if _, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: agent(1), Kind: "email", Value: "sam@gmail.com", Reason: "stop"}); err != nil {
		t.Errorf("Suppress(sam@gmail.com): %v", err)
	}
	if got, want := suppressions(t, s), []string{"email sam@gmail.com"}; !slices.Equal(got, want) {
		t.Errorf("suppressions = %q, want %q", got, want)
	}
}

func TestSuppressRefusesInvalidEntries(t *testing.T) {
	s, _ := newStore(t)

	for _, e := range []fleetclient.Suppression{
		{AgentID: agent(1), Kind: "handle", Value: " @ ", Reason: "stop"},
		{AgentID: agent(1), Kind: "handle", Value: "in/jane doe", Reason: "stop"},
		{AgentID: agent(1), Kind: "phone", Value: "+1 555 0100", Reason: "stop"},
		{AgentID: agent(1), Kind: "", Value: "info@example.com", Reason: "stop"},
		{AgentID: agent(1), Kind: "email", Value: "not an address", Reason: "stop"},
		{AgentID: agent(1), Kind: "domain", Value: "localhost", Reason: "stop"},
		{AgentID: "", Kind: "email", Value: "info@example.com", Reason: "stop"},
		{AgentID: "bot-6", Kind: "email", Value: "info@example.com", Reason: "stop"},
	} {
		if added, err := s.Suppress(t.Context(), e); !errors.Is(err, fleet.ErrInvalid) || added {
			t.Errorf("Suppress(%+v) = %v, %v, want ErrInvalid", e, added, err)
		}
	}
	if n := count(t, s, "suppressions") + count(t, s, "events"); n != 0 {
		t.Errorf("%d rows written for refused entries, want 0", n)
	}
}

func TestHandleSuppressionBlocksEveryBot(t *testing.T) {
	s, _ := newStore(t)

	added, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: agent(2), Kind: "handle", Value: " @IN/Jane-Doe ", Reason: "stop"})
	if err != nil || !added {
		t.Fatalf("Suppress(handle) = %v, %v, want added", added, err)
	}
	if got := suppressions(t, s); !slices.Equal(got, []string{"handle " + jane}) {
		t.Errorf("suppressions = %q, want the handle in lower case without @", got)
	}
	for slot := 1; slot <= 5; slot++ {
		if got := reasonFor(t, s, connect(slot)); got != "suppressed" {
			t.Errorf("agent %d's check = %q, want suppressed", slot, got)
		}
	}
	if added, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: agent(3), Kind: "handle", Value: jane, Reason: "stop"}); err != nil || added {
		t.Errorf("suppressing the handle again = %v, %v, want not added", added, err)
	}
	wantNoHandleInEvents(t, s)
}
