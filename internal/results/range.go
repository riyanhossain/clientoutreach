package results

import (
	"fmt"
	"math"
)

// z is the normal quantile for a 95% range.
const z = 1.959963984540054

// Range is the 95% Wilson score range of Count/Of, as fractions; Of 0 gives
// 0 to 1.
type Range struct {
	Count, Of int
	Low, High float64
}

// RangeOf returns the 95% Wilson score range of count out of of. Wilson,
// unlike count/of ± a margin, stays within 0 to 1 and is honest about 0 of
// 20.
func RangeOf(count, of int) Range {
	r := Range{Count: count, Of: of, Low: 0, High: 1}
	if of <= 0 {
		return r
	}
	n, p := float64(of), float64(count)/float64(of)
	d := 1 + z*z/n
	centre := (p + z*z/(2*n)) / d
	half := z / d * math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
	r.Low, r.High = math.Max(0, centre-half), math.Min(1, centre+half)
	return r
}

// Words gives the rate per 100 with its range, "6 per 100 (likely 3 to
// 12)", or the counts and "too few to say" below ShowRateFrom.
func (r Range) Words() string {
	if r.Of < ShowRateFrom {
		return fmt.Sprintf("%d of %d: too few to say", r.Count, r.Of)
	}
	return fmt.Sprintf("%.0f per 100 (likely %.0f to %.0f)",
		100*float64(r.Count)/float64(r.Of), 100*r.Low, 100*r.High)
}

// Arm is the measures of one campaign, or one of its angles, for the leads
// enrolled in a window.
type Arm struct {
	CampaignID, VariantID    int64 // VariantID 0: the whole campaign
	Name                     string
	Enrolled, Contacted      int
	Counted                  int // the denominator of every rate
	Replied, Positive, Stops int // among Counted
	CostMicros               int64
}

// PositiveRate is positive replies among the counted.
func (a Arm) PositiveRate() Range { return RangeOf(a.Positive, a.Counted) }

// ReplyRate is replies among the counted.
func (a Arm) ReplyRate() Range { return RangeOf(a.Replied, a.Counted) }

// StopRate is requests to stop among the counted.
func (a Arm) StopRate() Range { return RangeOf(a.Stops, a.Counted) }
