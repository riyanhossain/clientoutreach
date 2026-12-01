package experiment_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

func TestOutcomeCountsOnlyLeadsEnrolledDuringIt(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	v1 := f.variant(c, "A", true)
	v2 := f.variant(c, "B", true)

	// Enrolled before the experiment starts: must not be counted.
	beforeEnr, beforeLead := f.enrol(c, v1, t0.Add(-24*time.Hour))
	f.sent(beforeEnr, beforeLead, t0.Add(-23*time.Hour))
	f.inbound(beforeLead, "interested", t0.Add(-20*time.Hour))

	// Start the experiment at t0.
	f.watch()
	exp, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok {
		t.Fatalf("FindRunning = (%+v, %v, %v)", exp, ok, err)
	}

	// Enrolled during the experiment: must be counted.
	for i := range 2 {
		enr, lead := f.enrol(c, v1, t0.Add(time.Duration(i+1)*time.Hour))
		f.sent(enr, lead, t0.Add(time.Duration(i+2)*time.Hour))
		if i == 0 {
			f.inbound(lead, "interested", t0.Add(24*time.Hour))
		}
	}
	enrB, leadB := f.enrol(c, v2, t0.Add(time.Hour))
	f.sent(enrB, leadB, t0.Add(2*time.Hour))

	// While running (after SettleDays), Outcome measures [StartedAt, now),
	// excluding the pre-experiment lead.
	f.clock.Advance(20 * 24 * time.Hour)
	runningOut, err := f.svc.Outcome(t.Context(), exp)
	if err != nil {
		t.Fatalf("running Outcome: %v", err)
	}
	if runningOut.Arms[0].Enrolled != 2 || runningOut.Arms[0].Counted != 2 || runningOut.Arms[0].Positive != 1 {
		t.Errorf("running arm A = %+v, want enrolled 2 counted 2 positive 1", runningOut.Arms[0])
	}
	if runningOut.Arms[1].Enrolled != 1 || runningOut.Arms[1].Counted != 1 || runningOut.Arms[1].Positive != 0 {
		t.Errorf("running arm B = %+v, want enrolled 1 counted 1 positive 0", runningOut.Arms[1])
	}

	// End the experiment now.
	endAt := f.clock.Now()
	f.setVariantActive(v2, false)
	f.watch()

	// Enrolled at and after EndedAt: must not be counted in the ended experiment.
	atEndEnr, atEndLead := f.enrol(c, v1, endAt)
	f.sent(atEndEnr, atEndLead, endAt.Add(time.Hour))
	afterEnr, afterLead := f.enrol(c, v2, endAt.Add(24*time.Hour))
	f.sent(afterEnr, afterLead, endAt.Add(25*time.Hour))

	// Advance so even post-end leads would have settled if they were in scope.
	f.clock.Advance(20 * 24 * time.Hour)

	ended := f.list()[0]
	out, err := f.svc.Outcome(t.Context(), ended)
	if err != nil {
		t.Fatalf("Outcome: %v", err)
	}
	if len(out.Arms) != 2 {
		t.Fatalf("Outcome arms = %d, want 2", len(out.Arms))
	}
	if out.Arms[0].VariantID != v1 || out.Arms[0].Enrolled != 2 || out.Arms[0].Counted != 2 || out.Arms[0].Positive != 1 {
		t.Errorf("arm A = %+v, want variant %d enrolled 2 counted 2 positive 1", out.Arms[0], v1)
	}
	if out.Arms[1].VariantID != v2 || out.Arms[1].Enrolled != 1 || out.Arms[1].Counted != 1 || out.Arms[1].Positive != 0 {
		t.Errorf("arm B = %+v, want variant %d enrolled 1 counted 1 positive 0", out.Arms[1], v2)
	}
	if out.Verdict.State != "too_early" {
		t.Errorf("verdict state = %q, want too_early", out.Verdict.State)
	}
	if out.DaysToGo != 0 {
		t.Errorf("ended experiment DaysToGo = %d, want 0", out.DaysToGo)
	}
}

func TestDaysToGoFromRecentPace(t *testing.T) {
	t.Run("bottleneck arm sets DaysToGo", func(t *testing.T) {
		f := newFixture(t)
		c := f.campaign("Dentists", "active")
		v1 := f.variant(c, "A", true)
		v2 := f.variant(c, "B", true)

		f.watch()
		f.clock.Advance(30 * 24 * time.Hour)
		now := f.clock.Now()

		// Arm A: 20 settled + 28 enrolled & contacted in the last 14 days (2/day).
		// Needs 100 - 48 = 52 more contacts -> 26 days + 14 settle = 40 days.
		for range 20 {
			enr, lead := f.enrol(c, v1, now.AddDate(0, 0, -25))
			f.sent(enr, lead, now.AddDate(0, 0, -24))
		}
		for range 28 {
			enr, lead := f.enrol(c, v1, now.AddDate(0, 0, -5))
			f.sent(enr, lead, now.AddDate(0, 0, -4))
		}
		// Arm B: 30 settled + 14 enrolled & contacted in the last 14 days (1/day).
		// Needs 100 - 44 = 56 more contacts -> 56 days + 14 settle = 70 days.
		for range 30 {
			enr, lead := f.enrol(c, v2, now.AddDate(0, 0, -25))
			f.sent(enr, lead, now.AddDate(0, 0, -24))
		}
		for range 14 {
			enr, lead := f.enrol(c, v2, now.AddDate(0, 0, -5))
			f.sent(enr, lead, now.AddDate(0, 0, -4))
		}

		exp, _, _ := f.svc.FindRunning(t.Context(), c)
		out, err := f.svc.Outcome(t.Context(), exp)
		if err != nil {
			t.Fatalf("Outcome: %v", err)
		}
		if out.DaysToGo != 70 {
			t.Fatalf("DaysToGo = %d, want 70 (arms: %+v)", out.DaysToGo, out.Arms)
		}
	})

	t.Run("no enrolments in last 14 days returns -1", func(t *testing.T) {
		f := newFixture(t)
		c := f.campaign("Dentists", "active")
		v1 := f.variant(c, "A", true)
		v2 := f.variant(c, "B", true)

		f.watch()
		f.clock.Advance(30 * 24 * time.Hour)
		now := f.clock.Now()

		for _, v := range []int64{v1, v2} {
			for range 10 {
				enr, lead := f.enrol(c, v, now.AddDate(0, 0, -25))
				f.sent(enr, lead, now.AddDate(0, 0, -24))
			}
		}

		exp, _, _ := f.svc.FindRunning(t.Context(), c)
		out, err := f.svc.Outcome(t.Context(), exp)
		if err != nil {
			t.Fatalf("Outcome: %v", err)
		}
		if out.DaysToGo != -1 {
			t.Fatalf("DaysToGo = %d, want -1", out.DaysToGo)
		}
	})

	t.Run("one stalled arm returns -1", func(t *testing.T) {
		f := newFixture(t)
		c := f.campaign("Dentists", "active")
		v1 := f.variant(c, "A", true)
		f.variant(c, "B", true)

		f.watch()
		f.clock.Advance(20 * 24 * time.Hour)
		now := f.clock.Now()

		for range 14 {
			f.enrol(c, v1, now.AddDate(0, 0, -3))
		}

		exp, _, _ := f.svc.FindRunning(t.Context(), c)
		out, err := f.svc.Outcome(t.Context(), exp)
		if err != nil {
			t.Fatalf("Outcome: %v", err)
		}
		if out.DaysToGo != -1 {
			t.Fatalf("DaysToGo = %d, want -1", out.DaysToGo)
		}
	})

	t.Run("zero once every arm reaches MinCounted", func(t *testing.T) {
		f := newFixture(t)
		c := f.campaign("Dentists", "active")
		v1 := f.variant(c, "A", true)
		v2 := f.variant(c, "B", true)

		f.watch()
		f.clock.Advance(30 * 24 * time.Hour)
		now := f.clock.Now()

		for _, v := range []int64{v1, v2} {
			for range results.MinCounted {
				enr, lead := f.enrol(c, v, now.AddDate(0, 0, -25))
				f.sent(enr, lead, now.AddDate(0, 0, -24))
			}
		}

		exp, _, _ := f.svc.FindRunning(t.Context(), c)
		out, err := f.svc.Outcome(t.Context(), exp)
		if err != nil {
			t.Fatalf("Outcome: %v", err)
		}
		if out.DaysToGo != 0 {
			t.Fatalf("DaysToGo = %d, want 0", out.DaysToGo)
		}
	})

	t.Run("pre-experiment enrolments do not inflate recent pace", func(t *testing.T) {
		f := newFixture(t)
		c := f.campaign("Dentists", "active")
		v1 := f.variant(c, "A", true)
		v2 := f.variant(c, "B", true)

		// Enrol before the experiment starts (within the last 14 days of later now).
		for _, v := range []int64{v1, v2} {
			for range 14 {
				f.enrol(c, v, t0.Add(-24*time.Hour))
			}
		}

		f.watch()
		f.clock.Advance(2 * 24 * time.Hour)

		exp, _, _ := f.svc.FindRunning(t.Context(), c)
		out, err := f.svc.Outcome(t.Context(), exp)
		if err != nil {
			t.Fatalf("Outcome: %v", err)
		}
		if out.DaysToGo != -1 {
			t.Fatalf("DaysToGo = %d, want -1", out.DaysToGo)
		}
	})
}
