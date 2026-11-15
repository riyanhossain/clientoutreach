package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

func TestSystemPageShowsJobCountsAndSchedules(t *testing.T) {
	f := newFixture(t)
	f.jobs.Register("system.heartbeat", func(context.Context, json.RawMessage) error { return nil })
	f.jobs.Schedule("heartbeat", "system.heartbeat", time.Minute)
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	for range 2 {
		if _, err := f.jobs.Enqueue(t.Context(), "lead.score", map[string]int{"lead_id": 1}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
	}
	f.clk.Advance(40 * time.Second)

	body := f.get(t, "/system")

	for _, want := range []string{
		`<div class="k">Waiting to run</div><div class="v">2</div><div class="c">oldest queued 40 s ago</div>`,
		`<div class="k">Running now</div><div class="v">0</div>`,
		`<div class="k">Finished</div><div class="v">1</div>`,
		`<div class="k">Failed</div><div class="v">0</div>`,
		`<div class="k">Given up</div><div class="v">0</div>`,
		`<td class="id">Heartbeat</td><td class="opt"><span class="muted">Every minute</span></td><td class="num">11:42</td><td class="num">11:43</td>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("system page lacks %s", want)
		}
	}
}

func TestSystemPageShowsUptimeGaps(t *testing.T) {
	f := newFixture(t)
	f.addSpan(t, t0.Add(-5*time.Hour), t0.Add(-4*time.Hour-42*time.Minute)) // 06:42 to 07:00
	f.addSpan(t, t0.Add(-42*time.Minute), t0)                               // 11:00 to now

	body := f.get(t, "/system")

	if n := strings.Count(body, "Not running"); n != 1 {
		t.Errorf(`page shows %d "Not running" periods, want 1`, n)
	}
	for _, want := range []string{"16 Nov 07:00 to 11:00", "4 h", "Running since 11:00"} {
		if !strings.Contains(body, want) {
			t.Errorf("system page lacks %q", want)
		}
	}
}

func TestJobErrorTextIsEscaped(t *testing.T) {
	f := newFixture(t)
	f.jobs.Register("sitecheck.run", func(context.Context, json.RawMessage) error {
		return errors.New("<script>alert(1)</script>")
	})
	if _, err := f.jobs.Enqueue(t.Context(), "sitecheck.run", map[string]int{"lead_id": 1}, jobs.MaxAttempts(3)); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	body := f.get(t, "/system")

	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("job error text reached the page unescaped")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("job error text is missing from the failures list")
	}
	if !strings.Contains(body, "Check a site") {
		t.Error("failure row lacks the job's owner-facing name")
	}
}
