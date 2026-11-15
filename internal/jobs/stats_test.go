package jobs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

func TestStatsReportsQueueHealth(t *testing.T) {
	f := newFixture(t)
	f.q.Register("sequence.tick", (&counter{}).handle)
	f.q.Register("sitecheck.run", (&counter{err: errors.New("site timed out")}).handle)
	f.q.Schedule("sequence", "sequence.tick", 5*time.Minute)
	failing := f.mustEnqueue(t, "sitecheck.run")
	f.mustRunOnce(t)
	f.clk.Advance(3 * time.Minute)
	f.mustEnqueue(t, "nobody.handles", jobs.RunAt(t0.Add(time.Minute)))
	f.mustEnqueue(t, "nobody.handles", jobs.RunAt(t0.Add(time.Hour)))

	stats, err := f.q.Stats(t.Context())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	want := map[string]int{"done": 1, "queued": 3}
	if len(stats.ByStatus) != len(want) || stats.ByStatus["done"] != 1 || stats.ByStatus["queued"] != 3 {
		t.Errorf("ByStatus = %v, want %v", stats.ByStatus, want)
	}
	if stats.OldestQueued != 2*time.Minute {
		t.Errorf("OldestQueued = %v, want 2m: the retry has waited since +1m", stats.OldestQueued)
	}
	wantFailure := jobs.Failure{JobID: failing, Kind: "sitecheck.run", Error: "site timed out", At: t0}
	if len(stats.RecentFailures) != 1 || stats.RecentFailures[0] != wantFailure {
		t.Errorf("RecentFailures = %+v, want [%+v]", stats.RecentFailures, wantFailure)
	}
	wantSchedule := jobs.ScheduleInfo{
		Name: "sequence", Kind: "sequence.tick", Every: 5 * time.Minute,
		LastRunAt: t0, NextRunAt: t0.Add(5 * time.Minute),
	}
	if len(stats.Schedules) != 1 || stats.Schedules[0] != wantSchedule {
		t.Errorf("Schedules = %+v, want [%+v]", stats.Schedules, wantSchedule)
	}
}
