package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenPrintsTheOwnersLinkAgain(t *testing.T) {
	s := newScript(t, "scripts/fleet/open.sh", "Darwin", true)
	fleetKey, botKey := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	env := "TZ=UTC\nOUTREACH_FLEET_OWNER_KEY=" + fleetKey + "\nOUTREACH_BOT_1_OWNER_KEY=" + botKey + "\n"
	if err := os.WriteFile(filepath.Join(s.repo, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}

	out, ok := s.run()

	m := ownerLink.FindStringSubmatch(out)
	if !ok || m == nil || m[1] != fleetKey {
		t.Fatalf("open.sh printed %q, want the link with the fleet's owner key", out)
	}
	if strings.Contains(out, botKey) {
		t.Errorf("open.sh printed a bot's owner key: %q", out)
	}
	if calls := s.calls(); len(calls) > 0 {
		t.Errorf("open.sh ran docker: %v", calls)
	}
}

func TestOpenBeforeInstallSaysToInstall(t *testing.T) {
	s := newScript(t, "scripts/fleet/open.sh", "Linux", true)

	out, ok := s.run()

	if ok || !strings.Contains(out, "sh install.sh") || ownerLink.MatchString(out) {
		t.Errorf("open.sh with no owner key: succeeded %v, printed %q; want a failure saying to run sh install.sh", ok, out)
	}
}
