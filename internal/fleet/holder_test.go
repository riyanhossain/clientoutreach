package fleet_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestHolderIsTheContactRegistersHolder(t *testing.T) {
	s, _ := newStore(t)
	claim(t, s, fleetclient.Claim{Slot: 2, Email: "info@example.com", At: start})

	if slot, ok, err := s.Holder(t.Context(), "email", "info@example.com"); slot != 2 || !ok || err != nil {
		t.Errorf("Holder(a claimed address) = %d, %v, %v, want slot 2", slot, ok, err)
	}
	if slot, ok, err := s.Holder(t.Context(), "handle", "in/example"); ok || err != nil {
		t.Errorf("Holder(an unknown handle) = %d, %v, %v, want none", slot, ok, err)
	}
}
