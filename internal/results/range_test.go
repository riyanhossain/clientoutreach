package results_test

import (
	"math"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

func TestRangeOfMatchesWilson(t *testing.T) {
	// Expected values from the Wilson score formula with z = 1.96, to four places.
	cases := []struct {
		count, of int
		low, high float64
	}{
		{0, 0, 0, 1},
		{0, 20, 0, 0.1611},
		{6, 100, 0.0278, 0.1248},
		{20, 20, 0.8389, 1},
		{50, 100, 0.4038, 0.5962},
		{1, 3, 0.0615, 0.7923},
	}
	for _, c := range cases {
		r := results.RangeOf(c.count, c.of)
		if r.Count != c.count || r.Of != c.of ||
			math.Abs(r.Low-c.low) > 0.00005 || math.Abs(r.High-c.high) > 0.00005 {
			t.Errorf("RangeOf(%d, %d) = %+v, want low %.4f high %.4f", c.count, c.of, r, c.low, c.high)
		}
	}
}

func TestWordsBelowTwentyAreCounts(t *testing.T) {
	cases := []struct {
		count, of int
		want      string
	}{
		{0, 0, "0 of 0: too few to say"},
		{2, 14, "2 of 14: too few to say"},
		{19, 19, "19 of 19: too few to say"},
		{0, 20, "0 per 100 (likely 0 to 16)"},
		{6, 100, "6 per 100 (likely 3 to 12)"},
	}
	for _, c := range cases {
		if got := results.RangeOf(c.count, c.of).Words(); got != c.want {
			t.Errorf("RangeOf(%d, %d).Words() = %q, want %q", c.count, c.of, got, c.want)
		}
	}
}

func arm(name string, counted, positive, stops int) results.Arm {
	return results.Arm{Name: name, Counted: counted, Positive: positive, Stops: stops}
}

func TestCompareTooEarlySaysWhatIsMissing(t *testing.T) {
	v := results.Compare([]results.Arm{arm("A", 150, 4, 0), arm("B", 62, 2, 0)})
	if v.State != "too_early" || v.Better != -1 || v.Worse != -1 {
		t.Fatalf("verdict = %+v, want too_early with no better or worse", v)
	}
	for _, want := range []string{"B has 62 of the 100 contacts needed", "6 of the 10 positive replies needed"} {
		if !strings.Contains(v.Words, want) {
			t.Errorf("words %q do not say %q", v.Words, want)
		}
	}
	if strings.Contains(v.Words, "A has") {
		t.Errorf("words %q name A, which has enough contacts", v.Words)
	}
}

func TestCompareNoClearDifferenceWhenRangesOverlap(t *testing.T) {
	v := results.Compare([]results.Arm{arm("A", 200, 14, 0), arm("B", 200, 10, 0)})
	if v.State != "no_clear_difference" || v.Better != -1 || v.Worse != -1 {
		t.Fatalf("verdict = %+v, want no_clear_difference", v)
	}
	if !strings.Contains(v.Words, "200 counted") {
		t.Errorf("words %q do not give the counts", v.Words)
	}
}

func TestCompareMixedWhenTheBetterAngleHasMoreStops(t *testing.T) {
	v := results.Compare([]results.Arm{arm("A", 200, 4, 1), arm("B", 200, 30, 30)})
	if v.State != "mixed" || v.Better != -1 || v.Worse != -1 {
		t.Fatalf("verdict = %+v, want mixed", v)
	}
	if !strings.Contains(v.Words, "more people asked to stop") {
		t.Errorf("words %q do not say more people asked to stop", v.Words)
	}
}

func TestCompareClear(t *testing.T) {
	v := results.Compare([]results.Arm{arm("A", 200, 4, 1), arm("B", 200, 30, 2), arm("C", 200, 20, 1)})
	if v.State != "clear" || v.Better != 1 || v.Worse != 0 {
		t.Fatalf("verdict = %+v, want clear with B better than A", v)
	}
	if !strings.HasPrefix(v.Words, "B does better than A") {
		t.Errorf("words %q do not name the better and the worse angle", v.Words)
	}
}
