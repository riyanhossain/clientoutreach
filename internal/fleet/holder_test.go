package fleet_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestHolderIsTheContactRegistersHolder(t *testing.T) {
	s, _ := newStore(t)
	claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "info@example.com", At: start})

	if id, ok, err := s.Holder(t.Context(), "email", "info@example.com"); id != agent(2) || !ok || err != nil {
		t.Errorf("Holder(a claimed address) = %q, %v, %v, want agent 2", id, ok, err)
	}
	if id, ok, err := s.Holder(t.Context(), "handle", "in/example"); ok || err != nil {
		t.Errorf("Holder(an unknown handle) = %q, %v, %v, want none", id, ok, err)
	}
}
