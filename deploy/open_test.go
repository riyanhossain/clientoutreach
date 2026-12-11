package deploy

import (
	"strings"
	"testing"
)

func TestOpenPrintsTheSetupLinkWhileNeeded(t *testing.T) {
	s := newScript(t, "scripts/fleet/open.sh", "Darwin", true)

	out, ok := s.run()

	if !ok || !strings.Contains(out, setupLink) {
		t.Fatalf("open.sh printed %q, want the setup link", out)
	}
	if calls := strings.Join(s.calls(), "\n"); calls != "compose exec -T outreach outreach setup-link" {
		t.Errorf("open.sh ran %q, want only outreach setup-link", calls)
	}
}

func TestOpenPrintsTheAddressOnceTheOwnerExists(t *testing.T) {
	s := newScript(t, "scripts/fleet/open.sh", "Linux", true)
	s.env = append(s.env, "STUB_OWNER=1")

	out, ok := s.run()

	if !ok || strings.TrimSpace(out) != "An owner account exists. Sign in at http://127.0.0.1:7878." {
		t.Errorf("open.sh printed %q, want only where to sign in", out)
	}
}

func TestOpenBeforeInstallSaysToInstall(t *testing.T) {
	s := newScript(t, "scripts/fleet/open.sh", "Linux", true)
	s.env = append(s.env, "STUB_DOWN=1")

	out, ok := s.run()

	if ok || !strings.Contains(out, "sh install.sh") || strings.Contains(out, "/setup?code=") {
		t.Errorf("open.sh with outreach down: succeeded %v, printed %q; want a failure saying to run sh install.sh", ok, out)
	}
}
