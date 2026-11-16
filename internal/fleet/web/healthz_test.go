package web_test

import (
	"strings"
	"testing"
)

// The image's HEALTHCHECK, `outreach healthcheck`, asks the fleet's main
// screen for /healthz on 127.0.0.1:7878.
func TestHealthzAnswersOK(t *testing.T) {
	h := newHarness(t)

	if body := h.get(t, "/healthz"); strings.TrimSpace(body) != `{"ok":true}` {
		t.Errorf("GET /healthz = %q, want {\"ok\":true}", body)
	}
}
