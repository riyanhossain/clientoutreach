package results

import (
	"fmt"
	"strings"
)

// Verdict is Compare's judgement of two or more arms.
type Verdict struct {
	State         string // "too_early" | "no_clear_difference" | "mixed" | "clear"
	Better, Worse int    // indexes into the arms compared; -1 unless State is "clear"
	Words         string // plain words, with the counts and ranges
}

// Compare judges arms on positive replies per 100 by §17.2's four rules,
// first match wins. A difference is called only when every arm has the
// minimum sample and the two 95% ranges don't overlap (R7-4).
func Compare(arms []Arm) Verdict {
	v := Verdict{Better: -1, Worse: -1}
	var missing []string
	positive := 0
	for _, a := range arms {
		positive += a.Positive
		if a.Counted < MinCounted {
			missing = append(missing, fmt.Sprintf("%s has %d of the %d contacts needed", a.Name, a.Counted, MinCounted))
		}
	}
	if positive < MinPositive {
		missing = append(missing, fmt.Sprintf("the angles have %d of the %d positive replies needed", positive, MinPositive))
	}
	if len(missing) > 0 {
		v.State, v.Words = "too_early", "Too early: "+strings.Join(missing, "; ")+"."
		return v
	}

	best, worst := 0, 0
	for i, a := range arms {
		if rate(a) > rate(arms[best]) {
			best = i
		}
		if rate(a) < rate(arms[worst]) {
			worst = i
		}
	}
	b, w := arms[best], arms[worst]
	both := armWords(b) + "; " + armWords(w) + "."
	switch {
	case b.PositiveRate().Low <= w.PositiveRate().High:
		v.State, v.Words = "no_clear_difference", "No clear difference: "+both
	case b.StopRate().Low > w.StopRate().High:
		v.State = "mixed"
		v.Words = fmt.Sprintf("%s has more positive replies, but more people asked to stop: %s", b.Name, both)
	default:
		v.State, v.Better, v.Worse = "clear", best, worst
		v.Words = fmt.Sprintf("%s does better than %s: %s", b.Name, w.Name, both)
	}
	return v
}

func rate(a Arm) float64 { return float64(a.Positive) / float64(a.Counted) }

// armWords keeps every rate's count beside it, as §17.2's words on screen do.
func armWords(a Arm) string {
	return fmt.Sprintf("%s %s positive replies and %s asked to stop, %d counted",
		a.Name, a.PositiveRate().Words(), a.StopRate().Words(), a.Counted)
}
