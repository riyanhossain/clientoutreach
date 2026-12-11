package deploy

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// dokployCommand is what the guide has the owner paste under Advanced > Run
// Command. Dokploy puts "docker" in front and runs it in the folder that
// holds the Compose file and the .env it writes, whose COMPOSE_PROJECT_NAME
// names the project for both parts. The first part is Dokploy's own deploy;
// the second is install.sh's call, which creates the publisher's containers
// without starting them (R5-8).
const dokployCommand = "compose up -d --build --remove-orphans && docker " + publishingCreateCall

// dokployUnsafe holds the characters Dokploy v0.31.11 refuses in a custom
// command (sanitizeCommand in packages/server/src/utils/builders/compose.ts).
var dokployUnsafe = regexp.MustCompile("[;|`$(){}<>\n\\\\]")

// dokployRefuses says why Dokploy would refuse cmd, or "" when it accepts it.
func dokployRefuses(cmd string) string {
	if dokployUnsafe.MatchString(cmd) {
		return "shell control character"
	}
	if strings.Contains(cmd, "&&&") || strings.Contains(strings.ReplaceAll(cmd, "&&", ""), "&") {
		return "a single '&'"
	}
	for _, part := range strings.Split(cmd, "&&")[1:] {
		if !strings.HasPrefix(strings.TrimSpace(part), "docker compose ") {
			return "a chained command that is not docker compose"
		}
	}
	return ""
}

func TestDokployAcceptsTheGuidesCommand(t *testing.T) {
	cases := []struct{ cmd, want string }{
		{dokployCommand, ""},
		{"compose up -d; touch x", "shell control character"},
		{"compose up -d & docker compose ps", "a single '&'"},
		{"compose up -d &&& docker compose ps", "a single '&'"},
		{"compose up -d && sh install.sh", "a chained command that is not docker compose"},
	}
	for _, c := range cases {
		if got := dokployRefuses(c.cmd); got != c.want {
			t.Errorf("dokployRefuses(%q) = %q, want %q", c.cmd, got, c.want)
		}
	}
}

func TestGuideGivesTheDokployCommand(t *testing.T) {
	guide, err := os.ReadFile("../docs/guide/install.md")
	if err != nil {
		t.Fatal(err)
	}
	// The block sits inside a numbered step, so its lines are indented.
	lines := strings.Split(string(guide), "\n")
	for i := 1; i+1 < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == dokployCommand && strings.TrimSpace(lines[i-1]) == "```" &&
			strings.TrimSpace(lines[i+1]) == "```" {
			return
		}
	}
	t.Errorf("docs/guide/install.md has no code block holding exactly:\n%s", dokployCommand)
}

func TestDokployCommandCreatesEveryPublishingService(t *testing.T) {
	cfg := loadCompose(t, "publishing")
	var group []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		if cfg.Services[name].Labels["outreach.group"] == "publishing" {
			group = append(group, name)
		}
	}
	_, list, _ := strings.Cut(dokployCommand, "--no-recreate ")
	if created := slices.Sorted(slices.Values(strings.Fields(list))); !slices.Equal(created, group) {
		t.Errorf("the Dokploy command creates %v; the publishing group is %v", created, group)
	}
}
