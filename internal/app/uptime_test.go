package app

import (
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// newApp builds the app on a temporary data directory without running it.
func newApp(t *testing.T, clk *clock.Fake) *App {
	t.Helper()
	a, err := build(t.Context(), testConfig(t), clk, notify.WithRunner(noDesktop))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

func alertsOfKind(t *testing.T, a *App, k notify.Kind) []notify.Alert {
	t.Helper()
	all, err := a.notify.List(t.Context(), false)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	var out []notify.Alert
	for _, al := range all {
		if al.Kind == k {
			out = append(out, al)
		}
	}
	return out
}

func TestHeartbeatExtendsUptimeSpan(t *testing.T) {
	clk := clock.NewFake(t0)
	a := newApp(t, clk)
	if err := a.start(t.Context()); err != nil {
		t.Fatalf("start: %v", err)
	}

	clk.Advance(time.Minute)
	if _, err := a.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	var spans int
	var started, lastSeen int64
	err := a.db.QueryRow(`SELECT COUNT(*), MAX(started_at), MAX(last_seen_at) FROM uptime_spans`).Scan(&spans, &started, &lastSeen)
	if err != nil {
		t.Fatalf("reading uptime spans: %v", err)
	}
	if spans != 1 {
		t.Fatalf("%d uptime spans, want 1", spans)
	}
	if got := store.FromMs(started); !got.Equal(t0) {
		t.Errorf("span started at %v, want %v", got, t0)
	}
	if got, want := store.FromMs(lastSeen), t0.Add(time.Minute); !got.Equal(want) {
		t.Errorf("span last seen at %v, want %v", got, want)
	}
}

func TestLongGapRaisesNotRunningAlert(t *testing.T) {
	for _, tc := range []struct {
		name       string
		lastSeen   time.Duration // before start
		wantAlerts int
	}{
		{"previous span ended 8 hours ago", 8 * time.Hour, 1},
		{"previous span ended 10 minutes ago", 10 * time.Minute, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clk := clock.NewFake(t0)
			a := newApp(t, clk)
			_, err := a.db.Exec(`INSERT INTO uptime_spans (started_at, last_seen_at) VALUES (?, ?)`,
				store.Ms(t0.Add(-tc.lastSeen-time.Hour)), store.Ms(t0.Add(-tc.lastSeen)))
			if err != nil {
				t.Fatalf("adding previous span: %v", err)
			}

			if err := a.start(t.Context()); err != nil {
				t.Fatalf("start: %v", err)
			}

			alerts := alertsOfKind(t, a, notify.KindNotRunning)
			if len(alerts) != tc.wantAlerts {
				t.Fatalf("%d not_running alerts, want %d", len(alerts), tc.wantAlerts)
			}
			if tc.wantAlerts == 1 && !strings.Contains(alerts[0].Title, "8 h 0 min") {
				t.Errorf("alert title %q does not state the 8 h 0 min gap", alerts[0].Title)
			}
		})
	}
}

func TestBudgetReachedRaisesOneAlert(t *testing.T) {
	clk := clock.NewFake(t0)
	a := newApp(t, clk)
	if err := a.start(t.Context()); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := a.settings.Set(t.Context(), "llm_daily_budget_micros", int64(500_000)); err != nil {
		t.Fatalf("setting budget: %v", err)
	}
	addCall := func(costMicros int64) {
		t.Helper()
		_, err := a.db.Exec(`INSERT INTO llm_calls (at, task, model, prompt_id, prompt_version,
			input_tokens, output_tokens, cost_micros, duration_ms, status, error)
			VALUES (?, 'score', 'example/model', 'score', 1, 10, 10, ?, 100, 'ok', '')`, store.Ms(clk.Now()), costMicros)
		if err != nil {
			t.Fatalf("adding llm call: %v", err)
		}
	}
	heartbeat := func() {
		t.Helper()
		if err := a.heartbeat(t.Context(), nil); err != nil {
			t.Fatalf("heartbeat: %v", err)
		}
	}

	addCall(400_000)
	heartbeat()
	if n := len(alertsOfKind(t, a, notify.KindBudgetReached)); n != 0 {
		t.Fatalf("%d budget alerts below the budget, want 0", n)
	}

	addCall(100_000)
	heartbeat()
	clk.Advance(time.Minute)
	heartbeat()

	if n := len(alertsOfKind(t, a, notify.KindBudgetReached)); n != 1 {
		t.Errorf("%d budget alerts at the budget, want 1", n)
	}
}
