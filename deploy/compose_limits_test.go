package deploy

import (
	"maps"
	"slices"
	"testing"
)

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
