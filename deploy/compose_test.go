// Package deploy holds the tests for the Compose stack and the install
// scripts at the repository root (architecture-web §5).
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
	StopGrace     string            `json:"stop_grace_period"`
	CPUs          float64           `json:"cpus"`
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

// problems lists every way cfg breaks R8-4, invariant 12 and R6-1: a port
// published beyond loopback or by any service but outreach, a privileged
// service, a container per agent, a browser without its own /data volume, or
// a browser sharing a volume or a network with anything but outreach.
func problems(cfg composeConfig) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		s := cfg.Services[name]
		for _, p := range s.Ports {
			if p.HostIP != "127.0.0.1" {
				out = append(out, fmt.Sprintf("%s publishes %s on %q, not 127.0.0.1", name, p.Published, p.HostIP))
			}
		}
		// A browser sends its cookies to every port of a host, so only
		// outreach, behind the sign-in, may publish one.
		if name != "outreach" && len(s.Ports) > 0 {
			out = append(out, name+" publishes a port; only outreach may")
		}
		if s.Privileged || len(s.CapAdd) > 0 {
			out = append(out, name+" is privileged or adds capabilities")
		}
		if s.Labels["outreach.role"] == "bot" {
			out = append(out, name+" is a container per agent; agents run inside outreach")
		}
		if s.Labels["outreach.role"] == "env" {
			out = append(out, browserProblems(cfg, name)...)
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
		if name == "outreach" {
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

const (
	postizJWTSecret    = "compose-postiz-jwt-secret"
	postizDBPassword   = "compose-postiz-db-password"
	temporalDBPassword = "compose-temporal-db-password"
)

func browserKey(slot int) string { return fmt.Sprintf("compose-browser-%d-key", slot) }

// loadCompose reads docker-compose.yml as Compose does, with .env holding a
// time zone, browser view keys and Postiz secrets. Optional profiles are
// passed as --profile flags.
func loadCompose(t *testing.T, profiles ...string) composeConfig {
	t.Helper()
	return loadComposeWith(t, nil, profiles...)
}

// loadComposeWith is loadCompose with env added to .env's lines.
func loadComposeWith(t *testing.T, env []string, profiles ...string) composeConfig {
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
		"POSTIZ_JWT_SECRET="+postizJWTSecret,
		"POSTIZ_DB_PASSWORD="+postizDBPassword,
		"TEMPORAL_DB_PASSWORD="+temporalDBPassword,
	)
	for slot := 1; slot <= 5; slot++ {
		cmd.Env = append(cmd.Env, fmt.Sprintf("OUTREACH_BROWSER_%d_KEY=%s", slot, browserKey(slot)))
	}
	cmd.Env = append(cmd.Env, env...)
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
	want := []string{"browser-1", "browser-2", "browser-3", "browser-4", "browser-5", "docker-proxy", "outreach"}
	if got := slices.Sorted(maps.Keys(cfg.Services)); !slices.Equal(got, want) {
		t.Errorf("services = %v, want %v", got, want)
	}
	var ports []string
	for _, p := range cfg.Services["outreach"].Ports {
		ports = append(ports, fmt.Sprintf("%s:%s:%d", p.HostIP, p.Published, p.Target))
	}
	// 7809 is Postiz's own host name on a computer, behind outreach's session.
	if want := []string{"127.0.0.1:7878:7878", "127.0.0.1:7809:7809"}; !slices.Equal(ports, want) {
		t.Errorf("outreach publishes %v, want only %v", ports, want)
	}
}

// On a server only Caddy publishes ports, and only 80 and 443 (R8-4); every
// other check holds as on a computer.
func TestServerProfilePublishesOnlyCaddyOn80And443(t *testing.T) {
	cfg := loadComposeWith(t, []string{"OUTREACH_PUBLIC_URL=https://outreach.example.com",
		"OUTREACH_POSTIZ_PUBLIC_URL=https://outreach-postiz.example.com"}, "server", "publishing")
	caddy, ok := cfg.Services["caddy"]
	if !ok {
		t.Fatal("the server profile has no caddy service")
	}
	var ports []string
	for _, p := range caddy.Ports {
		ports = append(ports, fmt.Sprintf("%s:%d", p.Published, p.Target))
	}
	if !slices.Equal(ports, []string{"80:80", "443:443"}) {
		t.Errorf("caddy publishes %v, want 80:80 and 443:443", ports)
	}
	caddy.Ports = nil
	cfg.Services["caddy"] = caddy
	if p := problems(cfg); len(p) > 0 {
		t.Errorf("docker-compose.yml (server profile):\n%s", strings.Join(p, "\n"))
	}
	for _, key := range []string{"OUTREACH_PUBLIC_URL", "OUTREACH_POSTIZ_PUBLIC_URL"} {
		if caddy.Environment[key] == "" || cfg.Services["outreach"].Environment[key] != caddy.Environment[key] {
			t.Errorf("%s: caddy has %q, outreach %q; want the same address in both", key, caddy.Environment[key],
				cfg.Services["outreach"].Environment[key])
		}
	}
	postiz := cfg.Services["postiz"].Environment
	if postiz["MAIN_URL"] != "https://outreach-postiz.example.com" || postiz["FRONTEND_URL"] != postiz["MAIN_URL"] ||
		postiz["NEXT_PUBLIC_BACKEND_URL"] != "https://outreach-postiz.example.com/api" {
		t.Errorf("postiz MAIN_URL %q, FRONTEND_URL %q, NEXT_PUBLIC_BACKEND_URL %q; want its own domain",
			postiz["MAIN_URL"], postiz["FRONTEND_URL"], postiz["NEXT_PUBLIC_BACKEND_URL"])
	}
}

// On a computer Postiz answers at localhost:7809, and outreach knows it.
func TestComputerKeepsPostizOnLocalhost(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	if _, ok := cfg.Services["caddy"]; ok {
		t.Error("caddy runs without the server profile")
	}
	if got := cfg.Services["outreach"].Environment["OUTREACH_POSTIZ_PUBLIC_URL"]; got != "http://localhost:7809" {
		t.Errorf("outreach OUTREACH_POSTIZ_PUBLIC_URL = %q, want http://localhost:7809", got)
	}
	if got := cfg.Services["postiz"].Environment["NEXT_PUBLIC_BACKEND_URL"]; got != "http://localhost:7809/api" {
		t.Errorf("postiz NEXT_PUBLIC_BACKEND_URL = %q, want http://localhost:7809/api", got)
	}
}

// One service runs every agent, with the registry, the sign-in and every
// agent's data in one volume, under one memory limit the install can change
// (architecture-web §5, §6.4).
func TestComposeRunsEveryAgentInOneService(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	o := cfg.Services["outreach"]

	if o.ContainerName != "outreach" {
		t.Errorf("outreach container_name = %q, want outreach: the sampler and the Docker proxy know it by name", o.ContainerName)
	}
	if o.Build == nil || o.Image != "outreach:local" {
		t.Errorf("outreach build = %+v, image %q; want the repository's Dockerfile as outreach:local", o.Build, o.Image)
	}
	if !hasVolume(o.Volumes, "outreach-data", "/data", false) {
		t.Errorf("outreach volumes %+v missing outreach-data:/data", o.Volumes)
	}
	if int64(o.MemLimit) != 1<<30 {
		t.Errorf("outreach mem_limit = %d, want 1g by default", o.MemLimit)
	}
	if got := loadComposeWith(t, []string{"OUTREACH_MEMORY=2g"}).Services["outreach"].MemLimit; int64(got) != 2<<30 {
		t.Errorf("outreach mem_limit with OUTREACH_MEMORY=2g = %d, want 2g", got)
	}
	if !slices.Contains(cfg.Services["docker-proxy"].Command, "-allowfrom=outreach") {
		t.Errorf("docker-proxy command %v does not answer only outreach", cfg.Services["docker-proxy"].Command)
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		s := cfg.Services[name]
		for key := range s.Environment {
			if strings.Contains(key, "TOKEN") || strings.Contains(key, "OWNER_KEY") || key == "OUTREACH_BOT_SLOT" ||
				key == "OUTREACH_FLEET_URL" || key == "OUTREACH_SECRETS" {
				t.Errorf("%s still gets %s: agents have no tokens, owner keys or slots", name, key)
			}
		}
		for _, v := range s.Volumes {
			if strings.HasPrefix(v.Source, "bot-") || strings.Contains(v.Source, "secrets") {
				t.Errorf("%s mounts %s: agents keep their data and secrets in outreach-data", name, v.Source)
			}
		}
		for net := range s.Networks {
			if strings.HasPrefix(net, "bot-") {
				t.Errorf("%s joins %s: there are no per-bot networks", name, net)
			}
		}
	}
}

// safeConfig is a small stack that passes every check.
func safeConfig() composeConfig {
	browser := func(n string) service {
		return service{
			Labels:   map[string]string{"outreach.role": "env", "outreach.env": n},
			Volumes:  []volume{{Type: "volume", Source: "browser-" + n + "-data", Target: "/data"}},
			Networks: map[string]any{"browser-" + n + "-net": nil},
		}
	}
	return composeConfig{Services: map[string]service{
		"outreach": {
			Labels:   map[string]string{"outreach.role": "fleet"},
			Ports:    []port{{HostIP: "127.0.0.1", Published: "7878"}},
			Volumes:  []volume{{Type: "volume", Source: "outreach-data", Target: "/data"}},
			Networks: map[string]any{"control": nil, "browser-1-net": nil, "browser-2-net": nil},
		},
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
		{"port on every address", func(c composeConfig) { c.Services["outreach"].Ports[0].HostIP = "0.0.0.0" }, `outreach publishes 7878 on "0.0.0.0"`},
		{"port with no address", func(c composeConfig) { c.Services["outreach"].Ports[0].HostIP = "" }, `outreach publishes 7878 on ""`},
		{"privileged service", func(c composeConfig) { edit(c, "outreach", func(s *service) { s.Privileged = true }) }, "outreach is privileged"},
		{"added capability", func(c composeConfig) { edit(c, "browser-2", func(s *service) { s.CapAdd = []string{"NET_ADMIN"} }) }, "browser-2 is privileged"},
		{"a container per agent", func(c composeConfig) {
			c.Services["bot-1"] = service{Labels: map[string]string{"outreach.role": "bot"}}
		}, "bot-1 is a container per agent"},
		{"browser publishing a port", func(c composeConfig) {
			edit(c, "browser-1", func(s *service) { s.Ports = []port{{HostIP: "127.0.0.1", Published: "6080"}} })
		}, "browser-1 publishes a port"},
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
		}, "postiz publishes a port"},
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

func TestNoBrowserPublishesAPort(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	if p := problems(cfg); len(p) > 0 {
		t.Errorf("docker-compose.yml:\n%s", strings.Join(p, "\n"))
	}
	outreach := cfg.Services["outreach"]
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
		if _, ok := outreach.DependsOn[name]; !ok {
			t.Errorf("outreach depends_on is missing %s", name)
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
	want := map[string]map[string]string{"outreach": {}}
	for slot := 1; slot <= 5; slot++ {
		k := browserKey(slot)
		isKey[k] = true
		want["outreach"][fmt.Sprintf("OUTREACH_BROWSER_%d_KEY", slot)] = k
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

func TestEachBrowserNetworkHoldsOnlyItsBrowserAndOutreach(t *testing.T) {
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
		want := []string{browser, "outreach"}
		if !slices.Equal(members, want) {
			t.Errorf("network %s has members %v, want %v", net, members, want)
		}
	}
}

// Docker kills a container 10 seconds after asking it to stop by default,
// while the job queue gives its handlers 30 (architecture-r9 §9.1).
func TestOutreachHasAStopGracePeriodOf45s(t *testing.T) {
	if got := loadCompose(t).Services["outreach"].StopGrace; got != "45s" {
		t.Errorf("outreach stop_grace_period = %q, want 45s", got)
	}
}

func TestComposePassesTheCompanyDomain(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want string
	}{
		{[]string{"OUTREACH_COMPANY_DOMAIN=company.example.com"}, "company.example.com"},
		{nil, ""},
	} {
		env := loadComposeWith(t, c.env).Services["outreach"].Environment
		if got, ok := env["OUTREACH_COMPANY_DOMAIN"]; !ok || got != c.want {
			t.Errorf("with %v, outreach OUTREACH_COMPANY_DOMAIN = %q (set %v), want %q", c.env, got, ok, c.want)
		}
	}
}

// No browser or publishing container may take more than one CPU, and a
// browser no more than half of one, so on a 2-vCPU server outreach keeps a
// full CPU beside any one of them or any two browsers.
func TestBrowserAndPublishingContainersHaveCPULimits(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		s := cfg.Services[name]
		limit := 0.0
		switch {
		case s.Labels["outreach.role"] == "env":
			limit = 0.5
		case s.Labels["outreach.group"] == "publishing":
			limit = 1
		default:
			continue
		}
		if s.CPUs <= 0 || s.CPUs > limit {
			t.Errorf("%s cpus = %v, want more than 0 and at most %v", name, s.CPUs, limit)
		}
	}
}
