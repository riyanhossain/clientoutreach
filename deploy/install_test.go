package deploy

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// tokenLine is one bot's token in .env, by slot; install.sh writes 64 hex digits.
var tokenLine = regexp.MustCompile(`(?m)^OUTREACH_BOT_([1-5])_TOKEN=(.*)$`)

// tokens returns the slots and values of env's bot tokens, in order.
func tokens(env string) (slots string, values []string) {
	for _, m := range tokenLine.FindAllStringSubmatch(env, -1) {
		slots += m[1]
		values = append(values, m[2])
	}
	return slots, values
}

func newToken(v string) bool { return regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(v) }

// ownerKeyLine is one service's owner key in .env: FLEET, or BOT_n.
var ownerKeyLine = regexp.MustCompile(`(?m)^OUTREACH_(FLEET|BOT_[1-5])_OWNER_KEY=(.*)$`)

// ownerKeys returns the services and values of env's owner keys, in order.
func ownerKeys(env string) (services []string, values []string) {
	for _, m := range ownerKeyLine.FindAllStringSubmatch(env, -1) {
		services = append(services, m[1])
		values = append(values, m[2])
	}
	return services, values
}

// ownerLink is the link install.sh and open.sh print: the main screen with
// the fleet's owner key, which the fleet exchanges for a cookie.
var ownerLink = regexp.MustCompile(`http://127\.0\.0\.1:7878/\?key=([0-9a-f]{64})`)

// browserKeyLine is one browser environment's view key in .env, by slot.
var browserKeyLine = regexp.MustCompile(`(?m)^OUTREACH_BROWSER_([1-5])_KEY=(.*)$`)

// browserKeys returns the slots and values of env's browser keys, in order.
func browserKeys(env string) (slots string, values []string) {
	for _, m := range browserKeyLine.FindAllStringSubmatch(env, -1) {
		slots += m[1]
		values = append(values, m[2])
	}
	return slots, values
}

func TestInstallScriptIsPortable(t *testing.T) {
	tests := []struct {
		uname    string
		docker   bool
		env      string
		wantHint string
	}{
		{"Darwin", false, "", "Docker is not installed: get Docker Desktop"},
		{"Linux", false, "", "Docker is not installed: install Docker Engine for your distribution (https://docs.docker.com/engine/install/)"},
		{"Darwin", true, "STUB_NO_COMPOSE=1", "Docker Compose is missing: update Docker Desktop or OrbStack"},
		{"Linux", true, "STUB_NO_COMPOSE=1", "The Docker Compose plugin is missing: install the docker-compose-plugin package"},
	}
	for _, tt := range tests {
		t.Run(tt.uname+" "+tt.wantHint[:20], func(t *testing.T) {
			s := newScript(t, "install.sh", tt.uname, tt.docker)
			s.env = append(s.env, tt.env)
			out, ok := s.run()
			if ok {
				t.Fatalf("install.sh succeeded; output:\n%s", out)
			}
			if strings.TrimSpace(out) == "" || strings.Count(strings.TrimSpace(out), "\n") > 0 || !strings.Contains(out, tt.wantHint) {
				t.Errorf("output = %q, want the one sentence %q", out, tt.wantHint)
			}
		})
	}
	for _, uname := range []string{"Darwin", "Linux"} {
		t.Run(uname+" installs", func(t *testing.T) {
			s := newScript(t, "install.sh", uname, true)
			out, ok := s.run()
			if !ok || !ownerLink.MatchString(out) {
				t.Fatalf("install.sh failed or printed no link:\n%s", out)
			}
		})
	}
}

func TestInstallTwiceCreatesEachFileOnceAndKeepsVolumes(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	if out, ok := s.run(); !ok {
		t.Fatalf("first run failed:\n%s", out)
	}
	env := s.read(".env")
	if !regexp.MustCompile(`(?m)^TZ=\S+$`).MatchString(env) {
		t.Fatalf(".env = %q, want a time zone", env)
	}
	slots, values := tokens(env)
	if slots != "12345" {
		t.Fatalf(".env has tokens for slots %q, want one for each of 1 to 5", slots)
	}
	seen := map[string]bool{}
	for i, v := range values {
		if !newToken(v) || seen[v] {
			t.Errorf("bot %d's token is not 64 new hex digits", i+1)
		}
		seen[v] = true
	}
	if strings.Contains(env, "OUTREACH_FLEET_TOKEN") {
		t.Error("a new .env holds a token shared by every bot")
	}
	services, keys := ownerKeys(env)
	if strings.Join(services, " ") != "FLEET BOT_1 BOT_2 BOT_3 BOT_4 BOT_5" {
		t.Fatalf(".env has owner keys for %v, want the fleet's and each bot's", services)
	}
	for i, v := range keys {
		if !newToken(v) || seen[v] {
			t.Errorf("%s's owner key is not 64 new hex digits", services[i])
		}
		seen[v] = true
	}
	s.write(s.repo+"/secrets/bot-2.env", "KEY=kept\n")
	if out, ok := s.run(); !ok {
		t.Fatalf("second run failed:\n%s", out)
	}

	if got := s.read(".env"); got != env {
		t.Errorf(".env changed on the second run: %q, want %q", got, env)
	}
	if got := s.read("secrets/bot-2.env"); got != "KEY=kept\n" {
		t.Errorf("secrets/bot-2.env = %q; the second run overwrote it", got)
	}
	if got := s.mode(".env"); got != 0o600 {
		t.Errorf(".env mode = %o, want 600", got)
	}
	if got := s.mode("secrets"); got != 0o700 {
		t.Errorf("secrets mode = %o, want 700", got)
	}
	for _, f := range []string{"bot-1.env", "bot-3.env", "bot-4.env", "bot-5.env"} {
		if got := s.mode("secrets/" + f); got != 0o600 {
			t.Errorf("secrets/%s mode = %o, want 600", f, got)
		}
		if got := s.read("secrets/" + f); got != "" {
			t.Errorf("secrets/%s = %q, want empty", f, got)
		}
	}
	ups := 0
	for _, c := range s.calls() {
		if strings.Contains(c, "volume") || strings.Contains(c, " down") || strings.Contains(c, " -v ") && !strings.HasPrefix(c, "run ") {
			t.Errorf("install.sh ran %q; it must leave volumes alone", c)
		}
		if c == "compose up --detach --build --force-recreate" {
			ups++
		}
	}
	if ups != 2 {
		t.Errorf("install.sh rebuilt and restarted %d times in two runs, want 2; calls:\n%s", ups, strings.Join(s.calls(), "\n"))
	}
}

func TestInstallAddsMissingBotTokensAndKeepsTheRest(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	older := "TZ=Europe/Berlin\nOUTREACH_FLEET_TOKEN=" + strings.Repeat("ab", 32) +
		"\nOUTREACH_BOT_2_TOKEN=" + strings.Repeat("cd", 32) + "\n"
	if err := os.WriteFile(filepath.Join(s.repo, ".env"), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, ok := s.run(); !ok {
		t.Fatalf("install.sh failed:\n%s", out)
	}

	env := s.read(".env")
	if !strings.HasPrefix(env, older) {
		t.Fatalf(".env = %q; install.sh changed what it already held", env)
	}
	slots, values := tokens(strings.TrimPrefix(env, older))
	if slots != "1345" {
		t.Fatalf("install.sh added tokens for slots %q, want 1, 3, 4 and 5", slots)
	}
	for _, v := range values {
		if !newToken(v) {
			t.Errorf("an added token %q is not 64 hex digits", v)
		}
	}
}

func TestInstallHandsSecretsToTheBotsUserOnlyWhenItCannotReadThem(t *testing.T) {
	for _, unreadable := range []bool{false, true} {
		s := newScript(t, "install.sh", "Linux", true)
		if unreadable {
			s.env = append(s.env, "STUB_UNREADABLE=1")
		}
		if out, ok := s.run(); !ok {
			t.Fatalf("install.sh failed:\n%s", out)
		}
		chowned := strings.Contains(strings.Join(s.calls(), "\n"), "chown 65532:65532 /s/bot-1.env /s/bot-2.env /s/bot-3.env /s/bot-4.env /s/bot-5.env")
		if chowned != unreadable {
			t.Errorf("unreadable %v: handed the secrets files over = %v", unreadable, chowned)
		}
	}
}

func TestUninstallRemovesContainersAndKeepsVolumes(t *testing.T) {
	s := newScript(t, "install.sh", "Darwin", true)
	out, ok := s.run("--uninstall")
	if !ok {
		t.Fatalf("install.sh --uninstall failed:\n%s", out)
	}
	if !strings.Contains(out, "Your data is still in these Docker volumes") {
		t.Errorf("output = %q, want where the data volumes are", out)
	}
	calls := strings.Join(s.calls(), "\n")
	if !strings.Contains(calls, "compose --profile publishing down\n") || strings.Contains(calls, "down -v") || strings.Contains(calls, "--volumes") || strings.Contains(calls, "volume rm") {
		t.Errorf("calls = %q, want compose --profile publishing down without removing volumes", calls)
	}
}

// The one link the owner opens carries the fleet's own key: never a bot's.
func TestInstallPrintsTheOwnersLinkWithTheFleetsKey(t *testing.T) {
	s := newScript(t, "install.sh", "Darwin", true)
	out, ok := s.run()
	if !ok {
		t.Fatalf("install.sh failed:\n%s", out)
	}
	services, keys := ownerKeys(s.read(".env"))
	m := ownerLink.FindStringSubmatch(out)
	if m == nil || len(services) == 0 || services[0] != "FLEET" || m[1] != keys[0] {
		t.Fatalf("install.sh printed %q, want the link with the fleet's owner key", out)
	}
	for _, k := range keys[1:] {
		if strings.Contains(out, k) {
			t.Errorf("install.sh printed a bot's owner key:\n%s", out)
		}
	}
	if !strings.Contains(out, "sh scripts/fleet/open.sh") {
		t.Errorf("install.sh did not say how to print the link again:\n%s", out)
	}
}

// An install from before owner keys gains them on its next run, and keeps
// every line it already had.
func TestInstallAddsMissingOwnerKeysAndKeepsTheRest(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	older := "TZ=Europe/Berlin\n"
	for n := 1; n <= 5; n++ {
		older += fmt.Sprintf("OUTREACH_BOT_%d_TOKEN=%s\n", n, strings.Repeat(fmt.Sprintf("%d", n), 64))
	}
	older += "OUTREACH_BOT_3_OWNER_KEY=" + strings.Repeat("ef", 32) + "\n"
	if err := os.WriteFile(filepath.Join(s.repo, ".env"), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, ok := s.run(); !ok {
		t.Fatalf("install.sh failed:\n%s", out)
	}

	env := s.read(".env")
	if !strings.HasPrefix(env, older) {
		t.Fatalf(".env = %q; install.sh changed what it already held", env)
	}
	services, keys := ownerKeys(strings.TrimPrefix(env, older))
	if strings.Join(services, " ") != "FLEET BOT_1 BOT_2 BOT_4 BOT_5" {
		t.Fatalf("install.sh added owner keys for %v, want the fleet and bots 1, 2, 4 and 5", services)
	}
	for _, v := range keys {
		if !newToken(v) {
			t.Errorf("an added owner key %q is not 64 hex digits", v)
		}
	}
}

func TestInstallWritesBrowserKeysOnceAndKeepsThem(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	out, ok := s.run()
	if !ok {
		t.Fatalf("first run failed:\n%s", out)
	}
	env := s.read(".env")
	slots, values := browserKeys(env)
	if slots != "12345" {
		t.Fatalf(".env has browser keys for slots %q, want 12345", slots)
	}
	seen := map[string]bool{}
	for i, v := range values {
		if !newToken(v) || seen[v] {
			t.Errorf("browser %d's key is not 64 distinct hex digits", i+1)
		}
		if strings.Contains(out, v) {
			t.Errorf("install.sh printed browser %d's view key", i+1)
		}
		seen[v] = true
	}
	if out2, ok := s.run(); !ok {
		t.Fatalf("second run failed:\n%s", out2)
	}
	if got := s.read(".env"); got != env {
		t.Errorf("second run changed .env")
	}

	// Upgrading an existing .env keeps browser keys already set and adds only missing ones.
	s2 := newScript(t, "install.sh", "Linux", true)
	kept := strings.Repeat("bc", 32)
	older := "TZ=Europe/Berlin\nOUTREACH_BROWSER_3_KEY=" + kept + "\n"
	if err := os.WriteFile(filepath.Join(s2.repo, ".env"), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, ok := s2.run(); !ok {
		t.Fatalf("upgrade run failed:\n%s", out)
	}
	upgraded := s2.read(".env")
	if !strings.HasPrefix(upgraded, older) {
		t.Fatalf(".env = %q; install.sh modified existing lines", upgraded)
	}
	addedSlots, addedValues := browserKeys(strings.TrimPrefix(upgraded, older))
	if addedSlots != "1245" {
		t.Fatalf("install.sh added browser keys for slots %q, want 1245", addedSlots)
	}
	for _, v := range addedValues {
		if !newToken(v) {
			t.Errorf("an added browser key %q is not 64 hex digits", v)
		}
	}
}
