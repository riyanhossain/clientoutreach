package web

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// The line chart's geometry in SVG units, from design/out/fleet.html.
const (
	lineW, lineH                       = 700, 276
	lineL, lineR, lineT, lineB         = 52, 12, 14, 28
	lineGridLines                      = 3 // intervals above zero
	ticksPerChart                      = 4 // labelled points before "Now"
	mebibyte                   float64 = 1 << 20
)

// window is a span of history drawn as buckets of equal width; each bucket
// shows the last sample taken in it.
type window struct {
	Name    string // "24 hours", "7 days"
	Buckets int
	Width   time.Duration
	Layout  string // how a bucket's start is labelled
}

func dayWindow() window {
	return window{Name: "24 hours", Buckets: 24, Width: time.Hour, Layout: "15:04"}
}

func weekWindow() window {
	return window{Name: "7 days", Buckets: 42, Width: 4 * time.Hour, Layout: "Mon"}
}

func (w window) since(now time.Time) time.Time { return now.Add(-time.Duration(w.Buckets) * w.Width) }

// lineChart is a line over a window, drawn on the server.
type lineChart struct {
	Label string
	Grid  []gridLine
	Path  string
	Ticks []tick
}

type gridLine struct{ Y, Label string }

type tick struct {
	X, Text, Anchor string
	Now             bool
}

// series is the window's buckets of value(sample); NaN where none was taken.
func series(samples []fleet.Sample, w window, now time.Time, value func(fleet.Sample) float64) []float64 {
	out := make([]float64, w.Buckets)
	for i := range out {
		out[i] = math.NaN()
	}
	since := w.since(now)
	for _, s := range samples {
		// A sample taken at now belongs to the last bucket, not past it.
		if i := min(int(s.At.Sub(since)/w.Width), w.Buckets-1); i >= 0 {
			out[i] = value(s)
		}
	}
	return out
}

// sum adds series bucket by bucket; a bucket no series measured stays NaN.
func sum(all [][]float64, buckets int) []float64 {
	out := make([]float64, buckets)
	for i := range out {
		out[i] = math.NaN()
		for _, s := range all {
			switch {
			case math.IsNaN(s[i]):
			case math.IsNaN(out[i]):
				out[i] = s[i]
			default:
				out[i] += s[i]
			}
		}
	}
	return out
}

// drawLine draws values against a scale of round steps, written by unit.
func drawLine(label string, values []float64, w window, now time.Time, unit func(float64) string) lineChart {
	top := 0.0
	for _, v := range values {
		if !math.IsNaN(v) {
			top = max(top, v)
		}
	}
	step := niceStep(top / lineGridLines)
	x := func(i int) float64 { return lineL + float64(i)*(lineW-lineL-lineR)/float64(len(values)-1) }
	y := func(v float64) float64 { return lineT + (lineH-lineT-lineB)*(1-v/(step*lineGridLines)) }

	c := lineChart{Label: label}
	for i := 0; i <= lineGridLines; i++ {
		v := step * float64(i)
		c.Grid = append(c.Grid, gridLine{Y: num(y(v)), Label: unit(v)})
	}
	var path strings.Builder
	pen := "M"
	for i, v := range values {
		if math.IsNaN(v) {
			pen = "M"
			continue
		}
		fmt.Fprintf(&path, "%s%s %s ", pen, num(x(i)), num(y(v)))
		pen = "L"
	}
	c.Path = strings.TrimSpace(path.String())
	last := len(values) - 1
	for k := 0; k < ticksPerChart; k++ {
		i := k * len(values) / ticksPerChart
		c.Ticks = append(c.Ticks, tick{X: num(x(i)), Anchor: "middle",
			Text: w.since(now).Add(time.Duration(i) * w.Width).In(now.Location()).Format(w.Layout)})
	}
	c.Ticks = append(c.Ticks, tick{X: num(x(last)), Text: "Now", Anchor: "end", Now: true})
	return c
}

// niceStep is the smallest of 1, 2 or 5 times a power of ten at least raw.
func niceStep(raw float64) float64 {
	if raw <= 0 {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 5} {
		if m*p >= raw {
			return m * p
		}
	}
	return 10 * p
}

func num(v float64) string { return fmt.Sprintf("%.1f", v) }

func memUnit(v float64) string { return fmt.Sprintf("%g MB", math.Round(v)) }

func cpuUnit(v float64) string { return fmt.Sprintf("%g%%", v) }

func memOf(s fleet.Sample) float64 { return float64(s.MemBytes) / mebibyte }

func cpuOf(s fleet.Sample) float64 { return float64(s.CPUMilli) / 10 }
