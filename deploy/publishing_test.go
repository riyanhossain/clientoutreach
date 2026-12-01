package deploy

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var publishingServices = []string{
	"postiz-postgres",
	"postiz-redis",
	"temporal-postgresql",
	"temporal",
	"postiz",
}

const publishingCreateCall = "compose --profile publishing create --no-recreate postiz-postgres postiz-redis temporal-postgresql temporal postiz"

var postizSecretLine = regexp.MustCompile(`(?m)^(POSTIZ_JWT_SECRET|POSTIZ_DB_PASSWORD|TEMPORAL_DB_PASSWORD)=(.*)$`)

func postizSecrets(env string) map[string]string {
	got := map[string]string{}
	for _, m := range postizSecretLine.FindAllStringSubmatch(env, -1) {
		got[m[1]] = m[2]
	}
	return got
}

func hasVolume(vols []volume, source, target string, readOnly bool) bool {
	for _, v := range vols {
		if v.Type == "volume" && v.Source == source && v.Target == target && v.ReadOnly == readOnly {
			return true
		}
	}
	return false
}

func TestPublishingIsCreatedNotStarted(t *testing.T) {
	base := loadCompose(t)
	for _, name := range publishingServices {
		if _, ok := base.Services[name]; ok {
			t.Errorf("publishing service %s appears without --profile publishing", name)
		}
		if _, ok := base.Services["fleet"].DependsOn[name]; ok {
			t.Errorf("fleet depends_on includes publishing service %s", name)
		}
	}

	for _, uname := range []string{"Darwin", "Linux"} {
		t.Run(uname, func(t *testing.T) {
			s := newScript(t, "install.sh", uname, true)
			out, ok := s.run()
			if !ok {
				t.Fatalf("install.sh failed:\n%s", out)
			}
			if !strings.Contains(out, "5.2 GB") {
				t.Errorf("install.sh output did not state the publishing disk footprint:\n%s", out)
			}
			created := false
			for _, c := range s.calls() {
				if c == publishingCreateCall {
					created = true
				}
				if strings.Contains(c, "publishing") && (strings.Contains(c, " up") || strings.Contains(c, " start") || strings.Contains(c, " restart")) {
					t.Errorf("install.sh started publishing with %q", c)
				}
			}
			if !created {
				t.Errorf("install.sh did not create publishing containers; calls:\n%s", strings.Join(s.calls(), "\n"))
			}
		})
	}
}

func TestPublishingServicesCarryRoleAndGroupLabels(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	want := map[string]struct {
		container string
		image     string
		memLimit  int64
	}{
		"postiz-postgres":     {"outreach-postiz-postgres", "postgres:17-alpine", 256 << 20},
		"postiz-redis":        {"outreach-postiz-redis", "redis:7.2-alpine", 128 << 20},
		"temporal-postgresql": {"outreach-temporal-postgresql", "postgres:17-alpine", 256 << 20},
		"temporal":            {"outreach-temporal", "temporalio/auto-setup:1.28.1", 512 << 20},
		"postiz":              {"outreach-postiz", "ghcr.io/gitroomhq/postiz-app:v2.26.0", 2048 << 20},
	}
	for _, name := range publishingServices {
		s, ok := cfg.Services[name]
		if !ok {
			t.Fatalf("publishing service %s is missing under --profile publishing", name)
		}
		if s.Labels["outreach.role"] != "service" {
			t.Errorf("%s outreach.role = %q, want service", name, s.Labels["outreach.role"])
		}
		if s.Labels["outreach.group"] != "publishing" {
			t.Errorf("%s outreach.group = %q, want publishing", name, s.Labels["outreach.group"])
		}
		w := want[name]
		if s.ContainerName != w.container {
			t.Errorf("%s container_name = %q, want %q", name, s.ContainerName, w.container)
		}
		if s.Image != w.image {
			t.Errorf("%s image = %q, want %q", name, s.Image, w.image)
		}
		if int64(s.MemLimit) != w.memLimit {
			t.Errorf("%s mem_limit = %d, want %d", name, s.MemLimit, w.memLimit)
		}
		if s.Restart != "unless-stopped" {
			t.Errorf("%s restart = %q, want unless-stopped", name, s.Restart)
		}
	}
	checkPublishingEnvAndVolumes(t, cfg)
}

func checkPublishingEnvAndVolumes(t *testing.T, cfg composeConfig) {
	t.Helper()
	fleet := cfg.Services["fleet"]
	if got := fleet.Environment["OUTREACH_POSTIZ_UI"]; got != "http://postiz:5000" {
		t.Errorf("fleet OUTREACH_POSTIZ_UI = %q, want http://postiz:5000", got)
	}
	if got := fleet.Environment["OUTREACH_PUBLISHING_DIR"]; got != "/publishing" {
		t.Errorf("fleet OUTREACH_PUBLISHING_DIR = %q, want /publishing", got)
	}
	if !hasVolume(fleet.Volumes, "publishing-config", "/publishing", false) {
		t.Errorf("fleet volumes %+v missing read-write publishing-config:/publishing", fleet.Volumes)
	}
	for slot := 1; slot <= 5; slot++ {
		bot := cfg.Services[fmt.Sprintf("bot-%d", slot)]
		if got := bot.Environment["OUTREACH_POSTIZ_API"]; got != "http://postiz:5000/api/public/v1" {
			t.Errorf("bot-%d OUTREACH_POSTIZ_API = %q, want http://postiz:5000/api/public/v1", slot, got)
		}
	}
	postiz := cfg.Services["postiz"]
	if !hasVolume(postiz.Volumes, "publishing-config", "/config", true) {
		t.Errorf("postiz volumes %+v missing read-only publishing-config:/config", postiz.Volumes)
	}
	if !hasVolume(postiz.Volumes, "postiz-uploads", "/uploads", false) {
		t.Errorf("postiz volumes %+v missing postiz-uploads:/uploads", postiz.Volumes)
	}
	if !strings.Contains(strings.Join(postiz.Command, " "), "/config/postiz.env") {
		t.Errorf("postiz command %q does not load /config/postiz.env", strings.Join(postiz.Command, " "))
	}
	for key, want := range map[string]string{
		"MAIN_URL":                     "http://localhost:7809",
		"FRONTEND_URL":                 "http://localhost:7809",
		"NEXT_PUBLIC_BACKEND_URL":      "http://localhost:7809/api",
		"BACKEND_INTERNAL_URL":         "http://localhost:3000",
		"JWT_SECRET":                   postizJWTSecret,
		"DATABASE_URL":                 "postgresql://postiz-user:" + postizDBPassword + "@postiz-postgres:5432/postiz-db-local",
		"REDIS_URL":                    "redis://postiz-redis:6379",
		"TEMPORAL_ADDRESS":             "temporal:7233",
		"IS_GENERAL":                   "true",
		"DISABLE_REGISTRATION":         "false",
		"NOT_SECURED":                  "true",
		"RUN_CRON":                     "true",
		"STORAGE_PROVIDER":             "local",
		"UPLOAD_DIRECTORY":             "/uploads",
		"NEXT_PUBLIC_UPLOAD_DIRECTORY": "/uploads",
	} {
		if got := postiz.Environment[key]; got != want {
			t.Errorf("postiz %s = %q, want %q", key, got, want)
		}
	}
	for _, unset := range []string{"STRIPE_PUBLISHABLE_KEY", "STRIPE_SECRET_KEY", "RESEND_API_KEY", "DISALLOW_PLUS", "API_LIMIT"} {
		if _, ok := postiz.Environment[unset]; ok {
			t.Errorf("postiz sets %s; CO-094 requires it to stay unset", unset)
		}
	}
	temporal := cfg.Services["temporal"]
	if temporal.Environment["ENABLE_ES"] != "false" || temporal.Environment["SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES"] != "true" {
		t.Errorf("temporal SQL visibility env: ENABLE_ES=%q SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES=%q",
			temporal.Environment["ENABLE_ES"], temporal.Environment["SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES"])
	}
}

func TestNoPublishingServicePublishesAPort(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	if p := problems(cfg); len(p) > 0 {
		t.Errorf("docker-compose.yml (publishing profile):\n%s", strings.Join(p, "\n"))
	}
	for _, name := range publishingServices {
		s, ok := cfg.Services[name]
		if !ok {
			t.Fatalf("publishing service %s is missing", name)
		}
		if len(s.Ports) > 0 {
			t.Errorf("publishing service %s publishes ports %+v, want none", name, s.Ports)
		}
	}
	found7809 := false
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		for _, p := range cfg.Services[name].Ports {
			if p.Published == "7809" {
				if name != "fleet" || p.HostIP != "127.0.0.1" || p.Target != 7878 {
					t.Errorf("port 7809 published by %s as %+v, want fleet 127.0.0.1:7809:7878", name, p)
				}
				found7809 = true
			}
		}
	}
	if !found7809 {
		t.Error("fleet does not publish 127.0.0.1:7809:7878")
	}
}

func TestNoBotSharesANetworkWithAnotherBot(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	if p := problems(cfg); len(p) > 0 {
		t.Errorf("docker-compose.yml (publishing profile):\n%s", strings.Join(p, "\n"))
	}
	wantPostizNets := []string{"bot-1-net", "bot-2-net", "bot-3-net", "bot-4-net", "bot-5-net", "postiz-net", "publish-net"}
	if got := slices.Sorted(maps.Keys(cfg.Services["postiz"].Networks)); !slices.Equal(got, wantPostizNets) {
		t.Errorf("postiz networks = %v, want %v", got, wantPostizNets)
	}
	if _, ok := cfg.Services["fleet"].Networks["publish-net"]; !ok {
		t.Error("fleet is not on publish-net")
	}
	if _, ok := cfg.Services["fleet"].Networks["postiz-net"]; ok {
		t.Error("fleet should not be on postiz-net")
	}
	for _, name := range []string{"postiz-postgres", "postiz-redis", "temporal-postgresql", "temporal"} {
		if got := slices.Sorted(maps.Keys(cfg.Services[name].Networks)); !slices.Equal(got, []string{"postiz-net"}) {
			t.Errorf("%s networks = %v, want [postiz-net]", name, got)
		}
	}
	for i := 1; i <= 5; i++ {
		botI := fmt.Sprintf("bot-%d", i)
		if got := slices.Sorted(maps.Keys(cfg.Services[botI].Networks)); !slices.Equal(got, []string{fmt.Sprintf("bot-%d-net", i)}) {
			t.Errorf("%s networks = %v, want [%s-net]", botI, got, botI)
		}
		for j := i + 1; j <= 5; j++ {
			botJ := fmt.Sprintf("bot-%d", j)
			for net := range cfg.Services[botI].Networks {
				if _, shared := cfg.Services[botJ].Networks[net]; shared {
					t.Errorf("%s and %s share network %s", botI, botJ, net)
				}
			}
		}
	}
}

func TestRerunKeepsPublishingStateAndData(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	if out, ok := s.run(); !ok {
		t.Fatalf("first run failed:\n%s", out)
	}
	firstEnv := s.read(".env")
	if out, ok := s.run(); !ok {
		t.Fatalf("second run failed:\n%s", out)
	}
	if got := s.read(".env"); got != firstEnv {
		t.Errorf(".env changed on re-run")
	}
	creates := 0
	for _, c := range s.calls() {
		if c == publishingCreateCall {
			creates++
		}
		if strings.Contains(c, "volume") || strings.Contains(c, " down") || strings.Contains(c, " stop") || strings.Contains(c, " start") || strings.Contains(c, " restart") {
			t.Errorf("install.sh ran %q; re-run must not start, stop or remove data", c)
		}
		if strings.Contains(c, "publishing") && strings.Contains(c, "--force-recreate") {
			t.Errorf("install.sh ran %q; re-run must not recreate publishing containers", c)
		}
	}
	if creates != 2 {
		t.Errorf("install.sh ran publishing create --no-recreate %d times in two runs, want 2; calls:\n%s", creates, strings.Join(s.calls(), "\n"))
	}
}

func TestInstallWritesPostizSecretsOnce(t *testing.T) {
	s := newScript(t, "install.sh", "Linux", true)
	if out, ok := s.run(); !ok {
		t.Fatalf("first run failed:\n%s", out)
	}
	env := s.read(".env")
	first := postizSecrets(env)
	seen := map[string]bool{}
	for _, key := range []string{"POSTIZ_JWT_SECRET", "POSTIZ_DB_PASSWORD", "TEMPORAL_DB_PASSWORD"} {
		v := first[key]
		if !newToken(v) || seen[v] {
			t.Errorf("%s = %q, want 64 distinct hex digits", key, v)
		}
		seen[v] = true
	}
	if out, ok := s.run(); !ok {
		t.Fatalf("second run failed:\n%s", out)
	}
	if got := postizSecrets(s.read(".env")); !maps.Equal(got, first) {
		t.Errorf("second run changed Postiz secrets: got %v, want %v", got, first)
	}

	// Upgrading an existing .env keeps any Postiz secret already set and adds only missing ones.
	s2 := newScript(t, "install.sh", "Linux", true)
	kept := strings.Repeat("aa", 32)
	older := "TZ=UTC\nPOSTIZ_DB_PASSWORD=" + kept + "\n"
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
	got := postizSecrets(upgraded)
	if got["POSTIZ_DB_PASSWORD"] != kept {
		t.Errorf("POSTIZ_DB_PASSWORD = %q, want kept %q", got["POSTIZ_DB_PASSWORD"], kept)
	}
	for _, key := range []string{"POSTIZ_JWT_SECRET", "TEMPORAL_DB_PASSWORD"} {
		if !newToken(got[key]) {
			t.Errorf("added %s = %q, want 64 hex digits", key, got[key])
		}
	}
}
