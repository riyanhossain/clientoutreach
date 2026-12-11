package jobs_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

func TestPruneKeepsJobsYoungerThanThirtyDays(t *testing.T) {
	f := newFixture(t)
	f.q.Register("lead.score", (&counter{}).handle)
	oldDone := f.mustEnqueue(t, "lead.score")
	oldDead := f.mustEnqueue(t, "nobody.handles")
	waiting := f.mustEnqueue(t, "lead.score", jobs.RunAt(t0.Add(365*24*time.Hour)))
	f.mustRunOnce(t)
	f.clk.Advance(time.Hour)
	youngDone := f.mustEnqueue(t, "lead.score")
	f.mustRunOnce(t)

	// youngDone finished exactly 30 days ago; the prune job itself is running.
	f.clk.Advance(30 * 24 * time.Hour)
	prune, err := f.q.Enqueue(t.Context(), "jobs.prune", nil)
	if err != nil {
		t.Fatalf("Enqueue(jobs.prune): %v", err)
	}
	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce ran %d jobs, want only jobs.prune", n)
	}

	for _, id := range []int64{oldDone, oldDead} {
		if f.jobExists(t, id) {
			t.Errorf("job %d, finished more than 30 days ago, was kept", id)
		}
	}
	for _, id := range []int64{youngDone, waiting, prune} {
		if !f.jobExists(t, id) {
			t.Errorf("job %d was deleted, want it kept", id)
		}
	}
	if job := f.mustJob(t, prune); job.status != "done" {
		t.Errorf("prune job = %+v, want done", job)
	}
}

func (f fixture) jobExists(t *testing.T, id int64) bool {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM jobs WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatalf("looking for job %d: %v", id, err)
	}
	return n == 1
}
