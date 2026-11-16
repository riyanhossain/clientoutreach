package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const upgradeScript = "scripts/fleet/upgrade-from-v1.sh"

// v1Fixture is a version 1 data directory with a database, a log and a
// secrets file.
func v1Fixture(t *testing.T) (dir string, files map[string]string) {
	t.Helper()
	dir = t.TempDir()
	files = map[string]string{
		"outreach.db":       "fixture database",
		"logs/outreach.log": "{}\n",
		"secrets.env":       "EMAIL_ADDRESS=bot@example.com\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, files
}

// newUpgrade prepares the upgrade script with a launchctl that lists no
// version 1 service, so a real one on the test machine is never consulted.
func newUpgrade(t *testing.T, uname string) *script {
	t.Helper()
	s := newScript(t, upgradeScript, uname, true)
	s.write(filepath.Join(s.stubs, "launchctl"), "#!/bin/sh\nprintf 'PID\\tStatus\\tLabel\\n'\n")
	return s
}

func unchanged(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Errorf("version 1's %s changed: %q, %v", name, got, err)
		}
	}
}

func TestUpgradeDryRunListsTheCopiesAndChangesNothing(t *testing.T) {
	src, files := v1Fixture(t)
	s := newUpgrade(t, "Linux")

	out, ok := s.run("--dry-run", src)
	if !ok {
		t.Fatalf("dry run failed:\n%s", out)
	}
	for _, want := range []string{"into the volume outreach_bot-1-data", "secrets.env to secrets/bot-1.env", "Dry run: nothing was changed."} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want %q", out, want)
		}
	}
	for _, c := range s.calls() {
		if strings.HasPrefix(c, "volume create") || strings.HasPrefix(c, "run ") && !strings.HasSuffix(c, "test -e /data/outreach.db") {
			t.Errorf("dry run ran %q", c)
		}
	}
	if _, err := os.Stat(filepath.Join(s.repo, "secrets")); !os.IsNotExist(err) {
		t.Errorf("dry run created secrets/: %v", err)
	}
	unchanged(t, src, files)
}

func TestUpgradeCopiesIntoBotOneAndLeavesTheOriginal(t *testing.T) {
	src, files := v1Fixture(t)
	s := newUpgrade(t, "Darwin")

	out, ok := s.run(src)
	if !ok {
		t.Fatalf("upgrade failed:\n%s", out)
	}
	calls := strings.Join(s.calls(), "\n")
	for _, want := range []string{
		"volume create --label com.docker.compose.project=outreach --label com.docker.compose.volume=bot-1-data outreach_bot-1-data",
		"run --rm -v " + src + ":/from:ro -v outreach_bot-1-data:/data busybox:1.37.0 sh -c cp -a /from/. /data/ && rm -f /data/secrets.env && chown -R 65532:65532 /data",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("calls = %q, want %q", calls, want)
		}
	}
	if got := s.read("secrets/bot-1.env"); got != files["secrets.env"] {
		t.Errorf("secrets/bot-1.env = %q, want version 1's secrets", got)
	}
	if got := s.mode("secrets/bot-1.env"); got != 0o600 {
		t.Errorf("secrets/bot-1.env mode = %o, want 600", got)
	}
	if !strings.Contains(out, "Next: run sh install.sh") {
		t.Errorf("output = %q, want the next step", out)
	}
	unchanged(t, src, files)
}

func TestUpgradeRefuses(t *testing.T) {
	tests := []struct {
		name, env, launchctl, want string
	}{
		{"while version 1's service is loaded", "", "PID\tStatus\tLabel\n123\t0\tcom.clientoutreach.outreach\n", "The version 1 service is still loaded"},
		{"when bot 1 already has a database", "STUB_BOT1_DATA=1", "PID\tStatus\tLabel\n", "Bot 1 already has a database"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, files := v1Fixture(t)
			s := newUpgrade(t, "Darwin")
			s.write(filepath.Join(s.stubs, "launchctl"), "#!/bin/sh\nprintf '"+strings.ReplaceAll(tt.launchctl, "\t", `\t`)+"'\n")
			s.env = append(s.env, tt.env)

			out, ok := s.run(src)
			if ok || !strings.Contains(out, tt.want) {
				t.Errorf("ok = %v, output = %q, want a refusal containing %q", ok, out, tt.want)
			}
			if strings.Contains(strings.Join(s.calls(), "\n"), "volume create") {
				t.Error("a refused upgrade created the volume")
			}
			unchanged(t, src, files)
		})
	}
}
