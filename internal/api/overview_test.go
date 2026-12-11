package api

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

func TestOverviewTotalsAreSumsOfAgents(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Web clients, Austin"), f.create("Accounting firm leads")
	f.strategy(a.ID, 1, "approved")
	la := f.lead(a.ID, "Harbour Dental Studio")
	f.send(a.ID, la, t0.Add(-2*time.Hour))
	f.send(a.ID, la, t0.Add(-time.Hour))
	f.send(a.ID, la, t0.Add(-24*time.Hour)) // yesterday
	f.message(a.ID, la, "in", "received", "interested", 0, t0.Add(-30*time.Minute))
	f.item(a.ID, la, "reply")
	f.item(a.ID, la, "sequence")
	f.spend(a.ID, 140_000)
	lb := f.lead(b.ID, "Kestrel Accounting")
	f.send(b.ID, lb, t0.Add(-3*time.Hour))
	f.postDraft(b.ID)
	f.spend(b.ID, 90_000)

	var v overviewJSON
	f.getJSON("/api/overview", &v)

	if len(v.Agents) != 2 || v.Agents[0].ID != a.ID || v.Agents[1].ID != b.ID {
		t.Fatalf("rows %+v, want agents A then B", v.Agents)
	}
	ra, rb := v.Agents[0], v.Agents[1]
	if ra.EmailsSent != 2 || rb.EmailsSent != 1 || ra.Replies != 1 || ra.NeedsYou != 2 || rb.NeedsYou != 1 ||
		ra.SpendMicros != 140_000 || rb.SpendMicros != 90_000 || ra.LeadsReady != 1 || rb.LeadsReady != 1 {
		t.Errorf("rows A %+v and B %+v do not match what was seeded", ra, rb)
	}
	if ra.State != "running" || rb.State != "planning" {
		t.Errorf("states %q and %q, want running and planning (no strategy yet)", ra.State, rb.State)
	}
	want := totalsJSON{
		NeedsYou: ra.NeedsYou + rb.NeedsYou, EmailsSent: ra.EmailsSent + rb.EmailsSent, EmailCap: ra.EmailCap + rb.EmailCap,
		Replies: ra.Replies + rb.Replies, Positive: ra.Positive + rb.Positive,
		SpendMicros: ra.SpendMicros + rb.SpendMicros, BudgetMicros: ra.BudgetMicros + rb.BudgetMicros,
	}
	if v.Totals != want {
		t.Errorf("totals %+v, want the rows' sums %+v", v.Totals, want)
	}
	days := v.SentPerDay
	if len(days) != chartDays || days[13].Day != "2026-12-10" || days[13].Emails != 3 || days[12].Emails != 1 {
		t.Errorf("sent per day %+v, want 14 days ending today with 3, and 1 yesterday", days)
	}
	if v.NeedsTotal != 3 || len(v.Needs) != 3 {
		t.Errorf("needs %d listed of %d, want all 3", len(v.Needs), v.NeedsTotal)
	}
	if v.Service != nil {
		t.Errorf("service %+v with no sample taken, want null", v.Service)
	}
}

func TestOverviewShowsTheServicesLatestSample(t *testing.T) {
	f := newFixture(t)
	err := f.reg.AddSamples(t.Context(), []fleet.Sample{
		{At: t0.Add(-10 * time.Minute), Container: "outreach", CPUMilli: 50, MemBytes: 100 << 20},
		{At: t0.Add(-time.Minute), Container: "outreach", CPUMilli: 88, MemBytes: 1075 << 20},
		{At: t0.Add(-time.Minute), Container: "browser-1", CPUMilli: 300, MemBytes: 310 << 20},
	})
	if err != nil {
		t.Fatalf("AddSamples: %v", err)
	}
	var v overviewJSON
	f.getJSON("/api/overview", &v)
	if v.Service == nil || v.Service.CPUMilli != 88 || v.Service.MemBytes != 1075<<20 {
		t.Errorf("service %+v, want the outreach container's latest sample", v.Service)
	}
}
