package deploy

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// searxngEngines are the only engines SearXNG may ask (architecture-r9 §6.5).
var searxngEngines = []string{"duckduckgo", "brave"}

// searxngSettings is deploy/searxng/settings.yml. Go reads no YAML, and the
// file is small and ours, so the settings tests pin its exact lines; a
// setting that a line cannot pin is kept simple instead.
func searxngSettings(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("searxng/settings.yml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// settingsKeys are the keys of the file's lines that are not comments, list
// items included ("  - name: brave" gives "name").
func settingsKeys(settings string) []string {
	var keys []string
	for _, line := range strings.Split(settings, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "- ")
		if key, _, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, "#") {
			keys = append(keys, key)
		}
	}
	return keys
}

// SearXNG is reached only by outreach, in every profile (R9-8).
func TestSearxngIsNeverPublished(t *testing.T) {
	env := []string{"OUTREACH_PUBLIC_URL=https://outreach.example.com",
		"OUTREACH_POSTIZ_PUBLIC_URL=https://outreach-postiz.example.com"}
	for _, profiles := range [][]string{nil, {"publishing"}, {"server", "publishing"}} {
		cfg := loadComposeWith(t, env, profiles...)
		s, ok := cfg.Services["searxng"]
		if !ok {
			t.Fatalf("with profiles %v there is no searxng service", profiles)
		}
		if len(s.Ports) > 0 {
			t.Errorf("with profiles %v searxng publishes %+v", profiles, s.Ports)
		}
		if nets := slices.Sorted(maps.Keys(s.Networks)); !slices.Equal(nets, []string{"search-net"}) {
			t.Errorf("searxng joins %v, want search-net only", nets)
		}
		for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
			if _, ok := cfg.Services[name].Networks["search-net"]; ok && name != "searxng" && name != "outreach" {
				t.Errorf("with profiles %v %s is on search-net; only outreach may reach searxng", profiles, name)
			}
		}
	}
	if got := loadCompose(t).Services["outreach"].Environment["OUTREACH_SEARXNG_URL"]; got != "http://searxng:8080" {
		t.Errorf("outreach OUTREACH_SEARXNG_URL = %q, want http://searxng:8080", got)
	}
}

func TestSearxngIsCappedAt512MB(t *testing.T) {
	s := loadCompose(t).Services["searxng"]
	if int64(s.MemLimit) != 512<<20 {
		t.Errorf("searxng mem_limit = %d, want 512m", s.MemLimit)
	}
	if s.CPUs <= 0 || s.CPUs > 1 {
		t.Errorf("searxng cpus = %v, want more than 0 and at most 1", s.CPUs)
	}
}

// The official image runs unmodified, pinned, with the other services'
// hardening, its settings read-only, and no key in git.
func TestSearxngRunsThePinnedImageHardenedWithItsSettingsReadOnly(t *testing.T) {
	s := loadCompose(t).Services["searxng"]
	if !regexp.MustCompile(`^searxng/searxng:\d{4}\.\d+\.\d+-[0-9a-f]+$`).MatchString(s.Image) || s.Build != nil {
		t.Errorf("searxng image %q (build %+v), want the official image pinned by a dated tag", s.Image, s.Build)
	}
	if s.ContainerName != "searxng" || s.Labels["outreach.role"] != "service" {
		t.Errorf("searxng container_name %q, labels %v; want searxng and outreach.role service", s.ContainerName, s.Labels)
	}
	if s.Restart != "unless-stopped" || !s.ReadOnly || !slices.Equal(s.CapDrop, []string{"ALL"}) ||
		!slices.Contains(s.SecurityOpt, "no-new-privileges:true") {
		t.Errorf("searxng restart %q, read_only %v, cap_drop %v, security_opt %v; want the hardened defaults",
			s.Restart, s.ReadOnly, s.CapDrop, s.SecurityOpt)
	}
	settings := false
	for _, v := range s.Volumes {
		settings = settings || (v.Type == "bind" && strings.HasSuffix(v.Source, "/deploy/searxng/settings.yml") &&
			v.Target == "/etc/searxng/settings.yml" && v.ReadOnly)
	}
	if !settings || !hasVolume(s.Volumes, "searxng-data", "/var/cache/searxng", false) {
		t.Errorf("searxng volumes %+v, want deploy/searxng/settings.yml read-only and searxng-data for its key", s.Volumes)
	}
	if _, ok := s.Environment["SEARXNG_SECRET"]; ok || slices.Contains(settingsKeys(searxngSettings(t)), "secret_key") {
		t.Error("a SearXNG secret key is set in git; the container writes its own at its first start")
	}
}

func TestSearxngSettingsEnableOnlyTheListedEngines(t *testing.T) {
	settings := searxngSettings(t)
	// keep_only removes every engine of SearXNG's defaults that it does not list.
	keep := "use_default_settings:\n  engines:\n    keep_only:\n"
	var kept []string
	for _, line := range strings.Split(settings, "\n") {
		if e, ok := strings.CutPrefix(line, "      - "); ok {
			kept = append(kept, e)
		}
	}
	if !strings.Contains(settings, keep) || !slices.Equal(kept, searxngEngines) {
		t.Errorf("use_default_settings keeps %v, want only %v", kept, searxngEngines)
	}
	// Each listed engine is turned on, since some are off in the defaults.
	for _, e := range searxngEngines {
		if !strings.Contains(settings, "\n  - name: "+e+"\n    disabled: false\n") {
			t.Errorf("engine %s is not turned on with disabled: false", e)
		}
	}
	var named []string
	for _, line := range strings.Split(settings, "\n") {
		if e, ok := strings.CutPrefix(line, "  - name: "); ok {
			named = append(named, e)
		}
	}
	if !slices.Equal(named, searxngEngines) {
		t.Errorf("engines names %v, want only %v", named, searxngEngines)
	}
}

func TestSearxngSettingsTurnJSONOnAndTheLimiterOff(t *testing.T) {
	settings := searxngSettings(t)
	for _, pinned := range []string{
		"\nsearch:\n",
		"\n  formats:\n    - json\n", // JSON is the only output
		"\nserver:\n  limiter: false\n",
	} {
		if !strings.Contains(settings, pinned) {
			t.Errorf("settings.yml has no %q", pinned)
		}
	}
	if n := strings.Count(settings, "\n    - "); n != 1 {
		t.Errorf("settings.yml lists %d output formats, want json only", n)
	}
}

func TestSearxngSettingsTurnOffWhatOutreachDoesNotUse(t *testing.T) {
	settings := searxngSettings(t)
	for _, pinned := range []string{
		"\n  enable_metrics: false\n",
		"\n  autocomplete: \"\"\n",
		"\n  favicon_resolver: \"\"\n",
		"\n  image_proxy: false\n",
		// No plugin is loaded: the tracker remover fetches rules from the web at
		// every start, and SearXNG asks only its engines (R9-8).
		"\nplugins: {}\n",
	} {
		if !strings.Contains(settings, pinned) {
			t.Errorf("settings.yml has no %q", pinned)
		}
	}
}

// Nothing hides who is asking: every outgoing setting, the user agent
// SearXNG sends included, stays SearXNG's own default (architecture-r9 §6.5).
func TestSearxngSettingsSetNoProxyAndNoUserAgent(t *testing.T) {
	forbidden := []string{"outgoing", "proxies", "using_tor_proxy", "source_ips", "useragent_suffix",
		"impersonate", "network", "retries"}
	for _, key := range settingsKeys(searxngSettings(t)) {
		if slices.Contains(forbidden, key) {
			t.Errorf("settings.yml sets %s", key)
		}
	}
}
