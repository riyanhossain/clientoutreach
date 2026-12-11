package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

type testResources struct {
	Window     string `json:"window"`
	Since      time.Time
	Containers []struct {
		Container string `json:"container"`
	}
	Agents []struct {
		ID          string `json:"id"`
		SpendMicros int64  `json:"spend_micros"`
		TokensIn    int64  `json:"tokens_in"`
		TokensOut   int64  `json:"tokens_out"`
		JobsRun     int    `json:"jobs_run"`
	}
}

func TestResourcesPerAgentFromSpendNotContainers(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Agent A"), f.create("Agent B")
	f.spend(a.ID, 130_000)
	f.spend(b.ID, 270_000)
	for id, tokens := range map[string][2]int64{
		a.ID: {120, 45},
		b.ID: {240, 90},
	} {
		_, err := f.svc(id).DB.ExecContext(t.Context(), `UPDATE llm_calls SET input_tokens = ?, output_tokens = ?
			WHERE id = (SELECT MAX(id) FROM llm_calls)`, tokens[0], tokens[1])
		if err != nil {
			t.Fatalf("setting token counts for %s: %v", id, err)
		}
		if _, err := f.svc(id).DB.ExecContext(t.Context(), `INSERT INTO jobs
			(kind, payload_json, status, run_at, attempts, max_attempts, last_error, created_at)
			VALUES ('fixture.job', '{}', 'done', ?, 1, 1, '', ?)`, store.Ms(t0), store.Ms(t0)); err != nil {
			t.Fatalf("seeding completed job for %s: %v", id, err)
		}
	}
	if err := f.reg.AddSamples(t.Context(), []fleet.Sample{
		{At: t0, Container: "outreach", CPUMilli: 135, MemBytes: 240 << 20},
		{At: t0, Container: "browser-1", CPUMilli: 42, MemBytes: 80 << 20},
	}); err != nil {
		t.Fatalf("adding container samples: %v", err)
	}

	h := New(Deps{
		Agents: f.host, Registry: f.reg, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: f.clk,
	})
	rec := get(h, "/api/resources")
	var got testResources
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/resources = %d %s", rec.Code, rec.Body)
	}
	if len(got.Agents) != 2 || got.Agents[0].ID != a.ID || got.Agents[1].ID != b.ID {
		t.Fatalf("resource agents = %+v, want both agents in registry order", got.Agents)
	}
	if got.Agents[0].SpendMicros != 130_000 || got.Agents[0].TokensIn != 120 || got.Agents[0].TokensOut != 45 ||
		got.Agents[0].JobsRun != 1 || got.Agents[1].SpendMicros != 270_000 ||
		got.Agents[1].TokensIn != 240 || got.Agents[1].TokensOut != 90 || got.Agents[1].JobsRun != 1 {
		t.Errorf("per-agent resource totals = %+v, want each agent's own spend, tokens and jobs", got.Agents)
	}
	if len(got.Containers) == 0 || got.Containers[0].Container != "outreach" {
		t.Errorf("resource containers = %+v, want the service sample", got.Containers)
	}
	for _, c := range got.Containers {
		if c.Container == a.ID || c.Container == b.ID {
			t.Errorf("agent %s was treated as a container", c.Container)
		}
	}
}

func TestResourcesAcceptsSevenDayWindow(t *testing.T) {
	f := newFixture(t)
	rec := get(f.h, "/api/resources?window=7d")
	var got testResources
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK || got.Window != "7d" {
		t.Errorf("GET /api/resources?window=7d = %d window %q, want 200 and 7d", rec.Code, got.Window)
	}
	if !got.Since.Equal(t0.AddDate(0, 0, -7)) {
		t.Errorf("seven-day range starts at %s, want %s", got.Since, t0.AddDate(0, 0, -7))
	}
}
