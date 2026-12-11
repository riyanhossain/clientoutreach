package deploy

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// setupLink is the link the stub's outreach setup-link prints.
const setupLink = "http://127.0.0.1:7878/setup?code=stub-setup-code"

func newToken(v string) bool { return regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(v) }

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
			if !ok || !strings.Contains(out, setupLink) {
				t.Fatalf("install.sh failed or printed no setup link:\n%s", out)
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
	// Agents have no tokens or owner keys; the sign-in replaces them (R8-3).
	if regexp.MustCompile(`(?m)^OUTREACH_(BOT_[1-5]|FLEET)_`).MatchString(env) {
		t.Errorf(".env = %q, want no bot tokens or owner keys", env)
	}
	if _, err := os.Stat(filepath.Join(s.repo, "secrets")); !os.IsNotExist(err) {
		t.Errorf("install.sh made a secrets folder (%v); each agent's secrets live in outreach-data", err)
	}
	if out, ok := s.run(); !ok {
		t.Fatalf("second run failed:\n%s", out)
	}

	if got := s.read(".env"); got != env {
		t.Errorf(".env changed on the second run: %q, want %q", got, env)
	}
	if got := s.mode(".env"); got != 0o600 {
		t.Errorf(".env mode = %o, want 600", got)
	}
	ups := 0
	for _, c := range s.calls() {
		if strings.Contains(c, "volume") || strings.Contains(c, " down") || strings.Contains(c, " -v ") {
			t.Errorf("install.sh ran %q; it must leave volumes alone", c)
		}
		if c == "compose up --detach --build --force-recreate --remove-orphans" {
			ups++
		}
	}
	if ups != 2 {
		t.Errorf("install.sh rebuilt and restarted %d times in two runs, want 2; calls:\n%s", ups, strings.Join(s.calls(), "\n"))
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
	if !strings.Contains(calls, "compose --profile publishing --profile server down\n") || strings.Contains(calls, "down -v") || strings.Contains(calls, "--volumes") || strings.Contains(calls, "volume rm") {
		t.Errorf("calls = %q, want compose --profile publishing --profile server down without removing volumes", calls)
	}
}

// Once outreach is healthy, install.sh prints what outreach setup-link
// prints: the one-time setup link, or where to sign in once the owner exists.
func TestInstallPrintsTheSetupLink(t *testing.T) {
	s := newScript(t, "install.sh", "Darwin", true)
	out, ok := s.run()
	if !ok || !strings.Contains(out, setupLink) || !strings.Contains(out, "sh scripts/fleet/open.sh") {
		t.Fatalf("install.sh printed %q, want the setup link and how to print it again", out)
	}
	calls := strings.Join(s.calls(), "\n")
	if i, j := strings.Index(calls, "compose ps --quiet outreach"), strings.Index(calls, "outreach setup-link"); i < 0 || j < i {
		t.Errorf("calls = %q, want outreach's health waited for before setup-link", calls)
	}

	s.env = append(s.env, "STUB_OWNER=1")
	out, ok = s.run()
	if !ok || !strings.Contains(out, "An owner account exists. Sign in at http://127.0.0.1:7878.") || strings.Contains(out, "/setup?code=") {
		t.Errorf("with an owner, install.sh printed %q, want where to sign in", out)
	}
}

// An older install's lines stay as they were; only missing keys are added.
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

	s2 := newScript(t, "install.sh", "Linux", true)
	kept := strings.Repeat("bc", 32)
	older := "TZ=Europe/Berlin\nOUTREACH_BOT_1_TOKEN=" + strings.Repeat("ab", 32) + "\nOUTREACH_BROWSER_3_KEY=" + kept + "\n"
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

// envLine returns the value of key in env, and whether it is there.
func envLine(env, key string) (string, bool) {
	m := regexp.MustCompile(`(?m)^` + key + `=(.*)$`).FindStringSubmatch(env)
	if m == nil {
		return "", false
	}
	return m[1], true
}

func TestInstallDomainStartsTheServerProfile(t *testing.T) {
	const serverUp = "compose --profile server up --detach --build --force-recreate --remove-orphans"
	tests := []struct {
		name        string
		args        []string
		app, postiz string
	}{
		{"default Postiz domain", []string{"--domain", "outreach.example.com"},
			"https://outreach.example.com", "https://outreach-postiz.example.com"},
		{"own Postiz domain", []string{"--domain", "outreach.example.com", "--postiz-domain", "social.example.org"},
			"https://outreach.example.com", "https://social.example.org"},
		{"local test", []string{"--domain", "outreach.localhost"},
			"https://outreach.localhost", "https://outreach-postiz.localhost"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScript(t, "install.sh", "Linux", true)
			if out, ok := s.run(tt.args...); !ok {
				t.Fatalf("install.sh %v failed:\n%s", tt.args, out)
			}
			env := s.read(".env")
			app, _ := envLine(env, "OUTREACH_PUBLIC_URL")
			postiz, _ := envLine(env, "OUTREACH_POSTIZ_PUBLIC_URL")
			if app != tt.app || postiz != tt.postiz {
				t.Errorf(".env has %q and %q, want %q and %q", app, postiz, tt.app, tt.postiz)
			}
			if got := s.mode(".env"); got != 0o600 {
				t.Errorf(".env mode = %o, want 600", got)
			}
			if !slices.Contains(s.calls(), serverUp) {
				t.Errorf("calls = %q, want %q", s.calls(), serverUp)
			}

			// A later run without --domain keeps the server as it is.
			if out, ok := s.run(); !ok {
				t.Fatalf("re-run failed:\n%s", out)
			}
			if got := s.read(".env"); got != env {
				t.Errorf("re-run changed .env to %q", got)
			}
			ups := 0
			for _, c := range s.calls() {
				if c == serverUp {
					ups++
				}
			}
			if ups != 2 {
				t.Errorf("calls = %q, want the server profile started on both runs", s.calls())
			}
		})
	}
}

func TestInstallNewDomainReplacesTheOld(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	s.run("--domain", "old.example.com")
	if out, ok := s.run("--domain", "new.example.com"); !ok {
		t.Fatalf("second run failed:\n%s", out)
	}
	env := s.read(".env")
	if strings.Count(env, "OUTREACH_PUBLIC_URL=") != 1 || strings.Count(env, "OUTREACH_POSTIZ_PUBLIC_URL=") != 1 ||
		!strings.Contains(env, "OUTREACH_PUBLIC_URL=https://new.example.com\n") ||
		!strings.Contains(env, "OUTREACH_POSTIZ_PUBLIC_URL=https://new-postiz.example.com\n") {
		t.Errorf(".env = %q, want only the new domain's lines", env)
	}
}

func TestInstallWithoutDomainChangesNothingForAComputer(t *testing.T) {
	s := newScript(t, "install.sh", "Darwin", true)
	if out, ok := s.run(); !ok {
		t.Fatalf("install.sh failed:\n%s", out)
	}
	if _, ok := envLine(s.read(".env"), "OUTREACH_PUBLIC_URL"); ok {
		t.Error(".env has OUTREACH_PUBLIC_URL without --domain")
	}
	for _, c := range s.calls() {
		if strings.Contains(c, "server") && !strings.Contains(c, "down") {
			t.Errorf("install.sh ran %q without --domain", c)
		}
	}
}

func TestInstallRefusesABadDomain(t *testing.T) {
	for _, args := range [][]string{
		{"--domain"},
		{"--domain", "localhost"},
		{"--domain", "https://outreach.example.com"},
		{"--domain", "outreach.example.com", "--postiz-domain", "a b.example.com"},
		{"--postiz-domain", "social.example.com"},
		{"--uninstall", "--domain", "outreach.example.com"},
		{"--company-domain"},
		{"--company-domain", "https://example.org"},
		{"--company-domain", "Example.org"},
	} {
		s := newScript(t, "install.sh", "Linux", true)
		if out, ok := s.run(args...); ok || !strings.Contains(out, "usage: sh install.sh") {
			t.Errorf("install.sh %v: ok %v, output %q; want the usage line", args, ok, out)
		}
		if _, err := os.Stat(filepath.Join(s.repo, ".env")); !os.IsNotExist(err) {
			t.Errorf("install.sh %v wrote .env", args)
		}
	}
}

func TestInstallWritesTheCompanyDomain(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	if out, ok := s.run("--company-domain", "company.example"); !ok {
		t.Fatalf("install.sh --company-domain failed:\n%s", out)
	}
	env := s.read(".env")
	if got, _ := envLine(env, "OUTREACH_COMPANY_DOMAIN"); got != "company.example" {
		t.Errorf(".env = %q, want OUTREACH_COMPANY_DOMAIN=company.example", env)
	}
	if got := s.mode(".env"); got != 0o600 {
		t.Errorf(".env mode = %o, want 600", got)
	}

	// A later run without it keeps it; a new one replaces it.
	if out, ok := s.run(); !ok || s.read(".env") != env {
		t.Fatalf("re-run: ok %v, .env %q; want it unchanged\n%s", ok, s.read(".env"), out)
	}
	if out, ok := s.run("--domain", "outreach.example.com", "--company-domain", "other.example"); !ok {
		t.Fatalf("second install failed:\n%s", out)
	}
	env = s.read(".env")
	if strings.Count(env, "OUTREACH_COMPANY_DOMAIN=") != 1 || !strings.Contains(env, "OUTREACH_COMPANY_DOMAIN=other.example\n") ||
		!strings.Contains(env, "OUTREACH_PUBLIC_URL=https://outreach.example.com\n") {
		t.Errorf(".env = %q, want only the new company domain, beside the server's address", env)
	}
}
