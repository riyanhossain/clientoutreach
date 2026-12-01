// Package deploy holds the tests for the Compose stack and the install and
// upgrade scripts at the repository root (architecture-fleet §3 and §12).
package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// composeConfig is the part of `docker compose config --format json` the
// checks read: Compose's own reading of the file, after interpolation and
// with short port syntax expanded.
type composeConfig struct {
	Services map[string]service `json:"services"`
}

// memLimit accepts both quoted ("268435456") and numeric (268435456) byte
// counts across Docker Compose versions.
type memLimit int64

func (m *memLimit) UnmarshalJSON(b []byte) error {
	n, err := strconv.ParseInt(string(bytes.Trim(b, `"`)), 10, 64)
	if err != nil {
		return err
	}
	*m = memLimit(n)
	return nil
}

type buildConfig struct {
	Context    string `json:"context"`
	Dockerfile string `json:"dockerfile"`
}

type service struct {
	ContainerName string            `json:"container_name"`
	Image         string            `json:"image"`
	Build         *buildConfig      `json:"build"`
	Restart       string            `json:"restart"`
	ReadOnly      bool              `json:"read_only"`
	MemLimit      memLimit          `json:"mem_limit"`
	Privileged    bool              `json:"privileged"`
	CapAdd        []string          `json:"cap_add"`
	CapDrop       []string          `json:"cap_drop"`
	SecurityOpt   []string          `json:"security_opt"`
	Tmpfs         []string          `json:"tmpfs"`
	Labels        map[string]string `json:"labels"`
	Ports         []port            `json:"ports"`
	Volumes       []volume          `json:"volumes"`
	Networks      map[string]any    `json:"networks"`
	Environment   map[string]string `json:"environment"`
	DependsOn     map[string]any    `json:"depends_on"`
	Command       []string          `json:"command"`
}

type port struct {
	HostIP    string `json:"host_ip"`
	Published string `json:"published"`
	Target    int    `json:"target"`
}

type volume struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
}

// problems lists every way cfg breaks invariants 11 to 13: a port published
// beyond loopback, a bot or browser publishing a port of its own, a
// privileged service, a bot or browser without its own /data volume, a bot
// sharing a network with another bot, a browser or docker-proxy, or a browser
// sharing a network with anything other than the fleet.
func problems(cfg composeConfig) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		s := cfg.Services[name]
		for _, p := range s.Ports {
			if p.HostIP != "127.0.0.1" {
				out = append(out, fmt.Sprintf("%s publishes %s on %q, not 127.0.0.1", name, p.Published, p.HostIP))
			}
		}
		if name == "docker-proxy" && len(s.Ports) > 0 {
			out = append(out, "docker-proxy publishes a port")
		}
		if s.Labels["outreach.group"] == "publishing" && len(s.Ports) > 0 {
			out = append(out, name+" is a publishing service and publishes a port")
		}
		if s.Privileged || len(s.CapAdd) > 0 {
			out = append(out, name+" is privileged or adds capabilities")
		}
		if s.Labels["outreach.role"] == "bot" {
			out = append(out, botProblems(cfg, name)...)
		}
		// Every port of 127.0.0.1 shares the browser's cookies, so only the
		// fleet, which holds every owner key, may receive the browser's
		// requests (architecture-fleet §3).
		if s.Labels["outreach.role"] == "bot" && len(s.Ports) > 0 {
			out = append(out, name+" publishes a port; the fleet publishes the bots' ports")
		}
		if s.Labels["outreach.role"] == "env" {
			out = append(out, browserProblems(cfg, name)...)
			if len(s.Ports) > 0 {
				out = append(out, name+" is a browser environment and publishes a port")
			}
		}
	}
	return out
}

func botProblems(cfg composeConfig, bot string) []string {
	var out []string
	data := ""
	for _, v := range cfg.Services[bot].Volumes {
		if v.Type == "volume" && v.Target == "/data" {
			data = v.Source
		}
	}
	if data == "" {
		out = append(out, bot+" has no volume at /data")
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		other := cfg.Services[name]
		if name == bot {
			continue
		}
		for _, v := range other.Volumes {
			if data != "" && v.Type == "volume" && v.Source == data {
				out = append(out, fmt.Sprintf("%s shares %s's volume %s", name, bot, data))
			}
		}
		role := other.Labels["outreach.role"]
		if role != "bot" && role != "env" && name != "docker-proxy" {
			continue
		}
		for net := range cfg.Services[bot].Networks {
			if _, ok := other.Networks[net]; ok {
				out = append(out, fmt.Sprintf("%s shares network %s with %s", bot, net, name))
			}
		}
	}
	return out
}

func browserProblems(cfg composeConfig, browser string) []string {
	var out []string
	data := ""
	for _, v := range cfg.Services[browser].Volumes {
		if v.Type == "volume" && v.Target == "/data" {
			data = v.Source
		}
	}
	if data == "" {
		out = append(out, browser+" has no volume at /data")
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		other := cfg.Services[name]
		if name == browser {
			continue
		}
		for _, v := range other.Volumes {
			if data != "" && v.Type == "volume" && v.Source == data {
				out = append(out, fmt.Sprintf("%s shares %s's volume %s", name, browser, data))
			}
		}
		if name == "fleet" {
			continue
		}
		for net := range cfg.Services[browser].Networks {
			if _, ok := other.Networks[net]; ok {
				out = append(out, fmt.Sprintf("%s shares network %s with %s", browser, net, name))
			}
		}
	}
	return out
}

// sharedToken is the one token an older install wrote to .env for every bot.
const sharedToken = "old-shared-token"

func botToken(slot int) string { return fmt.Sprintf("compose-bot-%d-token", slot) }

const (
	fleetOwnerKey      = "compose-fleet-owner-key"
	postizJWTSecret    = "compose-postiz-jwt-secret"
	postizDBPassword   = "compose-postiz-db-password"
	temporalDBPassword = "compose-temporal-db-password"
)

func botOwnerKey(slot int) string { return fmt.Sprintf("compose-bot-%d-owner-key", slot) }

func browserKey(slot int) string { return fmt.Sprintf("compose-browser-%d-key", slot) }

// loadCompose reads docker-compose.yml as Compose does, with .env holding a
// time zone, each bot's own token, owner keys, browser view keys, Postiz
// secrets and an older install's shared token. Optional profiles are passed
// as --profile flags.
func loadCompose(t *testing.T, profiles ...string) composeConfig {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed; CI runs this test")
	}
	args := []string{"compose", "--project-directory", "..", "-f", "../docker-compose.yml"}
	for _, p := range profiles {
		args = append(args, "--profile", p)
	}
	args = append(args, "config", "--format", "json")
	cmd := exec.Command("docker", args...)
	cmd.Env = append(os.Environ(),
		"TZ=UTC",
		"OUTREACH_FLEET_TOKEN="+sharedToken,
		"OUTREACH_FLEET_OWNER_KEY="+fleetOwnerKey,
		"POSTIZ_JWT_SECRET="+postizJWTSecret,
		"POSTIZ_DB_PASSWORD="+postizDBPassword,
		"TEMPORAL_DB_PASSWORD="+temporalDBPassword,
	)
	for slot := 1; slot <= 5; slot++ {
		cmd.Env = append(cmd.Env,
			fmt.Sprintf("OUTREACH_BOT_%d_TOKEN=%s", slot, botToken(slot)),
			fmt.Sprintf("OUTREACH_BOT_%d_OWNER_KEY=%s", slot, botOwnerKey(slot)),
			fmt.Sprintf("OUTREACH_BROWSER_%d_KEY=%s", slot, browserKey(slot)),
		)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v", err)
	}
	var cfg composeConfig
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("reading the config: %v", err)
	}
	return cfg
}

func TestComposePublishesOnlyLoopback(t *testing.T) {
	cfg := loadCompose(t)

	if p := problems(cfg); len(p) > 0 {
		t.Errorf("docker-compose.yml:\n%s", strings.Join(p, "\n"))
	}
	for _, name := range []string{"fleet", "bot-1", "bot-2", "bot-3", "bot-4", "bot-5",
		"browser-1", "browser-2", "browser-3", "browser-4", "browser-5", "docker-proxy"} {
		if _, ok := cfg.Services[name]; !ok {
			t.Errorf("service %s is missing", name)
		}
	}
}

// The fleet screen looks its own container up as "fleet", and the sampler
// stores readings under the name Docker reports. Without container_name
// Compose reports outreach-fleet-1, and the fleet's row has no reading.
func TestComposeGivesTheFleetAFixedContainerName(t *testing.T) {
	cfg := loadCompose(t)

	if got := cfg.Services["fleet"].ContainerName; got != "fleet" {
		t.Errorf("the fleet's container_name is %q, want %q", got, "fleet")
	}
}

// safeConfig is a small stack that passes every check.
func safeConfig() composeConfig {
	bot := func(n string) service {
		return service{
			Labels:   map[string]string{"outreach.role": "bot"},
			Volumes:  []volume{{Type: "volume", Source: "bot-" + n + "-data", Target: "/data"}},
			Networks: map[string]any{"bot-" + n + "-net": nil},
		}
	}
	browser := func(n string) service {
		return service{
			Labels:   map[string]string{"outreach.role": "env", "outreach.env": n},
			Volumes:  []volume{{Type: "volume", Source: "browser-" + n + "-data", Target: "/data"}},
			Networks: map[string]any{"browser-" + n + "-net": nil},
		}
	}
	return composeConfig{Services: map[string]service{
		"fleet": {
			Labels: map[string]string{"outreach.role": "fleet"},
			Ports: []port{{HostIP: "127.0.0.1", Published: "7878"}, {HostIP: "127.0.0.1", Published: "7801"},
				{HostIP: "127.0.0.1", Published: "7802"}},
			Volumes:  []volume{{Type: "volume", Source: "fleet-data", Target: "/data"}},
			Networks: map[string]any{"control": nil, "bot-1-net": nil, "bot-2-net": nil, "browser-1-net": nil, "browser-2-net": nil},
		},
		"bot-1":        bot("1"),
		"bot-2":        bot("2"),
		"browser-1":    browser("1"),
		"browser-2":    browser("2"),
		"docker-proxy": {Labels: map[string]string{"outreach.role": "service"}, Networks: map[string]any{"control": nil}},
	}}
}

func TestComposeChecksCatchEveryUnsafeChange(t *testing.T) {
	if p := problems(safeConfig()); len(p) > 0 {
		t.Fatalf("the safe stack has problems: %v", p)
	}
	edit := func(c composeConfig, name string, f func(s *service)) {
		s := c.Services[name]
		f(&s)
		c.Services[name] = s
	}
	tests := []struct {
		name   string
		change func(c composeConfig)
		want   string
	}{
		{"port on every address", func(c composeConfig) { c.Services["fleet"].Ports[1].HostIP = "0.0.0.0" }, `fleet publishes 7801 on "0.0.0.0"`},
		{"bot publishing its own port", func(c composeConfig) {
			edit(c, "bot-1", func(s *service) { s.Ports = []port{{HostIP: "127.0.0.1", Published: "7801"}} })
		}, "bot-1 publishes a port"},
		{"port with no address", func(c composeConfig) { c.Services["fleet"].Ports[0].HostIP = "" }, `fleet publishes 7878 on ""`},
		{"privileged service", func(c composeConfig) { edit(c, "fleet", func(s *service) { s.Privileged = true }) }, "fleet is privileged"},
		{"added capability", func(c composeConfig) { edit(c, "bot-2", func(s *service) { s.CapAdd = []string{"NET_ADMIN"} }) }, "bot-2 is privileged"},
		{"bot without a volume", func(c composeConfig) { edit(c, "bot-2", func(s *service) { s.Volumes = nil }) }, "bot-2 has no volume at /data"},
		{"bots sharing a volume", func(c composeConfig) { c.Services["bot-2"].Volumes[0].Source = "bot-1-data" }, "shares bot-1's volume bot-1-data"},
		{"bots sharing a network", func(c composeConfig) { c.Services["bot-2"].Networks["bot-1-net"] = nil }, "bot-1 shares network bot-1-net with bot-2"},
		{"bot on the proxy's network", func(c composeConfig) { c.Services["bot-1"].Networks["control"] = nil }, "bot-1 shares network control with docker-proxy"},
		{"bot on a browser's network", func(c composeConfig) { c.Services["bot-1"].Networks["browser-1-net"] = nil }, "bot-1 shares network browser-1-net with browser-1"},
		{"browser publishing a port", func(c composeConfig) {
			edit(c, "browser-1", func(s *service) { s.Ports = []port{{HostIP: "127.0.0.1", Published: "6080"}} })
		}, "browser-1 is a browser environment and publishes a port"},
		{"browser without a volume", func(c composeConfig) { edit(c, "browser-1", func(s *service) { s.Volumes = nil }) }, "browser-1 has no volume at /data"},
		{"browsers sharing a volume", func(c composeConfig) { c.Services["browser-2"].Volumes[0].Source = "browser-1-data" }, "shares browser-1's volume browser-1-data"},
		{"browsers sharing a network", func(c composeConfig) { c.Services["browser-2"].Networks["browser-1-net"] = nil }, "browser-1 shares network browser-1-net with browser-2"},
		{"browser on the proxy's network", func(c composeConfig) { c.Services["browser-1"].Networks["control"] = nil }, "browser-1 shares network control with docker-proxy"},
		{"proxy publishing", func(c composeConfig) {
			edit(c, "docker-proxy", func(s *service) { s.Ports = []port{{HostIP: "127.0.0.1", Published: "2375"}} })
		}, "docker-proxy publishes a port"},
		{"publishing service publishing a port", func(c composeConfig) {
			c.Services["postiz"] = service{
				Labels: map[string]string{"outreach.role": "service", "outreach.group": "publishing"},
				Ports:  []port{{HostIP: "127.0.0.1", Published: "5000"}},
			}
		}, "postiz is a publishing service and publishes a port"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := safeConfig()
			tt.change(c)
			got := strings.Join(problems(c), "\n")
			if !strings.Contains(got, tt.want) {
				t.Errorf("problems = %q, want one containing %q", got, tt.want)
			}
		})
	}
}

func TestComposeGivesEachBotOnlyItsOwnToken(t *testing.T) {
	cfg := loadCompose(t)
	isToken := map[string]bool{sharedToken: true}
	want := map[string]map[string]string{"fleet": {}}
	for slot := 1; slot <= 5; slot++ {
		isToken[botToken(slot)] = true
		want["fleet"][fmt.Sprintf("OUTREACH_BOT_%d_TOKEN", slot)] = botToken(slot)
		want[fmt.Sprintf("bot-%d", slot)] = map[string]string{"OUTREACH_FLEET_TOKEN": botToken(slot)}
	}

	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		got := map[string]string{}
		for key, value := range cfg.Services[name].Environment {
			if isToken[value] || strings.Contains(key, "TOKEN") {
				got[key] = value
			}
		}
		if !maps.Equal(got, want[name]) {
			t.Errorf("%s gets the tokens %v, want %v", name, got, want[name])
		}
	}
}

// The owner's browser reaches every screen through the fleet's one listener:
// the main screen on 7878, bot n's dashboard on 7800+n, and the publisher on 7809.
func TestComposePublishesEveryScreenOnTheFleet(t *testing.T) {
	cfg := loadCompose(t)
	var got []string
	for _, p := range cfg.Services["fleet"].Ports {
		got = append(got, fmt.Sprintf("%s:%s:%d", p.HostIP, p.Published, p.Target))
	}
	want := []string{"127.0.0.1:7878:7878", "127.0.0.1:7801:7878", "127.0.0.1:7802:7878", "127.0.0.1:7803:7878",
		"127.0.0.1:7804:7878", "127.0.0.1:7805:7878", "127.0.0.1:7809:7878"}
	if !slices.Equal(got, want) {
		t.Errorf("the fleet publishes %v, want %v", got, want)
	}
}

// Each service gets only its own owner key; the fleet also holds each bot's,
// to pass to that bot's dashboard.
func TestComposeGivesEachServiceOnlyItsOwnOwnerKey(t *testing.T) {
	cfg := loadCompose(t)
	isKey := map[string]bool{fleetOwnerKey: true}
	want := map[string]map[string]string{"fleet": {"OUTREACH_OWNER_KEY": fleetOwnerKey}}
	for slot := 1; slot <= 5; slot++ {
		isKey[botOwnerKey(slot)] = true
		want["fleet"][fmt.Sprintf("OUTREACH_BOT_%d_OWNER_KEY", slot)] = botOwnerKey(slot)
		want[fmt.Sprintf("bot-%d", slot)] = map[string]string{"OUTREACH_OWNER_KEY": botOwnerKey(slot)}
	}

	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		got := map[string]string{}
		for key, value := range cfg.Services[name].Environment {
			if isKey[value] || strings.Contains(key, "OWNER_KEY") {
				got[key] = value
			}
		}
		if !maps.Equal(got, want[name]) {
			t.Errorf("%s gets the owner keys %v, want %v", name, got, want[name])
		}
	}
}

func TestNoBrowserPublishesAPort(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	if p := problems(cfg); len(p) > 0 {
		t.Errorf("docker-compose.yml:\n%s", strings.Join(p, "\n"))
	}
	fleet := cfg.Services["fleet"]
	for slot := 1; slot <= 5; slot++ {
		name := fmt.Sprintf("browser-%d", slot)
		s, ok := cfg.Services[name]
		if !ok {
			t.Fatalf("service %s is missing", name)
		}
		if len(s.Ports) > 0 {
			t.Errorf("%s publishes ports %+v, want none", name, s.Ports)
		}
		checkBrowserService(t, slot, name, s)
		if _, ok := fleet.DependsOn[name]; !ok {
			t.Errorf("fleet depends_on is missing %s", name)
		}
	}
	checkBrowserKeys(t, cfg)
}

func checkBrowserService(t *testing.T, slot int, name string, s service) {
	t.Helper()
	if s.ContainerName != name {
		t.Errorf("%s container_name = %q, want %q", name, s.ContainerName, name)
	}
	if s.Build == nil || !strings.HasSuffix(filepath.ToSlash(s.Build.Context), "/deploy/browser") {
		t.Errorf("%s build = %+v, want deploy/browser", name, s.Build)
	}
	if s.Labels["outreach.role"] != "env" || s.Labels["outreach.env"] != strconv.Itoa(slot) {
		t.Errorf("%s labels = %v, want outreach.role=env outreach.env=%d", name, s.Labels, slot)
	}
	if !hasVolume(s.Volumes, fmt.Sprintf("browser-%d-data", slot), "/data", false) {
		t.Errorf("%s volumes %+v missing browser-%d-data:/data", name, s.Volumes, slot)
	}
	if !s.ReadOnly || !slices.Equal(s.CapDrop, []string{"ALL"}) || !slices.Equal(s.SecurityOpt, []string{"no-new-privileges:true"}) {
		t.Errorf("%s hardening: read_only=%v cap_drop=%v security_opt=%v", name, s.ReadOnly, s.CapDrop, s.SecurityOpt)
	}
	if int64(s.MemLimit) != 1<<30 || s.Restart != "unless-stopped" {
		t.Errorf("%s mem_limit=%d restart=%q, want 1g and unless-stopped", name, s.MemLimit, s.Restart)
	}
	if !slices.Contains(s.Tmpfs, "/tmp:rw,nosuid,nodev,size=256m") {
		t.Errorf("%s tmpfs = %v, want /tmp:rw,nosuid,nodev,size=256m", name, s.Tmpfs)
	}
	if s.Environment["TZ"] != "UTC" {
		t.Errorf("%s TZ = %q, want UTC", name, s.Environment["TZ"])
	}
}

func checkBrowserKeys(t *testing.T, cfg composeConfig) {
	t.Helper()
	isKey := map[string]bool{}
	want := map[string]map[string]string{"fleet": {}}
	for slot := 1; slot <= 5; slot++ {
		k := browserKey(slot)
		isKey[k] = true
		want["fleet"][fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", slot)] = k
		want[fmt.Sprintf("browser-%d", slot)] = map[string]string{"OUTREACH_VIEW_KEY": k}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		got := map[string]string{}
		for key, value := range cfg.Services[name].Environment {
			if isKey[value] || strings.Contains(key, "VIEW_KEY") || strings.Contains(key, "BROWSER_") {
				got[key] = value
			}
		}
		if !maps.Equal(got, want[name]) {
			t.Errorf("%s gets the browser keys %v, want %v", name, got, want[name])
		}
	}
}

func TestEachBrowserNetworkHoldsOnlyItsBrowserAndTheFleet(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	for slot := 1; slot <= 5; slot++ {
		browser := fmt.Sprintf("browser-%d", slot)
		net := fmt.Sprintf("browser-%d-net", slot)
		if got := slices.Sorted(maps.Keys(cfg.Services[browser].Networks)); !slices.Equal(got, []string{net}) {
			t.Errorf("%s networks = %v, want [%s]", browser, got, net)
		}
		var members []string
		for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
			if _, ok := cfg.Services[name].Networks[net]; ok {
				members = append(members, name)
			}
		}
		want := []string{browser, "fleet"}
		if !slices.Equal(members, want) {
			t.Errorf("network %s has members %v, want %v", net, members, want)
		}
	}
}

func TestNoBotJoinsABrowserNetwork(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	browserNets := map[string]bool{}
	for slot := 1; slot <= 5; slot++ {
		browserNets[fmt.Sprintf("browser-%d-net", slot)] = true
	}
	for _, s := range cfg.Services {
		if s.Labels["outreach.role"] == "env" {
			for net := range s.Networks {
				browserNets[net] = true
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		s := cfg.Services[name]
		if s.Labels["outreach.role"] != "bot" {
			continue
		}
		for net := range s.Networks {
			if browserNets[net] {
				t.Errorf("%s joins browser network %s", name, net)
			}
		}
	}
}
