//go:build !darwin

package notify_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/notify"
)

func TestAlertStoresRowWithoutRunningCommandOffMacOS(t *testing.T) {
	n, _, rec := newNotifier(t)

	if err := n.Alert(t.Context(), notify.KindHotLead, "title", "body", 7); err != nil {
		t.Fatalf("Alert: %v", err)
	}

	if len(rec.calls) != 0 {
		t.Errorf("runner called %d times, want 0 off macOS", len(rec.calls))
	}
	if got := len(mustList(t, n, false)); got != 1 {
		t.Errorf("got %d stored alerts, want 1", got)
	}
}
