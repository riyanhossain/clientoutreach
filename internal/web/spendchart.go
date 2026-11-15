package web

import (
	"fmt"
	"slices"
	"time"
)

// The spend chart's geometry in SVG units, from design/out/costs.html.
const (
	chartW, chartH                       = 1096, 220
	chartL, chartR, chartT, chartB       = 48, 8, 12, 28
	chartBarW                            = 22
	chartGridLines                       = 3 // intervals above zero
	centMicros                     int64 = 10_000
)

// spendChart is the Costs screen's bar chart, drawn on the server.
type spendChart struct {
	Grid   []chartLine
	Bars   []chartBar
	Labels []chartLabel
}

type chartLine struct{ Y, Label string }

type chartBar struct{ X, Y, H, Title string }

type chartLabel struct {
	X, Text string
	Today   bool
}

// drawSpend draws one bar per day with spend, against a scale of round
// amounts. perDay[0] is the day starting at first; the last is today.
func drawSpend(perDay []int64, first time.Time) spendChart {
	step := niceStep((slices.Max(perDay) + chartGridLines - 1) / chartGridLines)
	top := step * chartGridLines
	x := func(i int) float64 { return chartL + (float64(i)+0.5)*(chartW-chartL-chartR)/float64(len(perDay)) }
	y := func(v int64) float64 { return chartT + (chartH-chartT-chartB)*(1-float64(v)/float64(top)) }

	var c spendChart
	for v := int64(0); v <= top; v += step {
		c.Grid = append(c.Grid, chartLine{Y: num(y(v)), Label: money(v)})
	}
	for i, v := range perDay {
		if v > 0 {
			c.Bars = append(c.Bars, chartBar{X: num(x(i) - chartBarW/2), Y: num(y(v)), H: num(y(0) - y(v)),
				Title: first.AddDate(0, 0, i).Format("Mon 2 Jan") + ": " + money(v)})
		}
	}
	last := len(perDay) - 1
	for i := 0; i < last-3; i += 7 {
		c.Labels = append(c.Labels, chartLabel{X: num(x(i)), Text: first.AddDate(0, 0, i).Format("2 Jan")})
	}
	c.Labels = append(c.Labels, chartLabel{X: num(x(last)), Text: "Today", Today: true})
	return c
}

// niceStep is the smallest of 1, 2 or 5 cents times a power of ten that is
// at least micros, so gridlines fall on round amounts.
func niceStep(micros int64) int64 {
	for base := centMicros; ; base *= 10 {
		for _, m := range []int64{1, 2, 5} {
			if base*m >= micros {
				return base * m
			}
		}
	}
}

func num(f float64) string { return fmt.Sprintf("%.1f", f) }
