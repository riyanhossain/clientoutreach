package web

import (
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

// stripDays is how many days the sequence strip spans.
const stripDays = 10

// Mark kinds on the sequence strip and the lead timeline (design README).
const (
	markSent      = "sent" // also "the bot did it" on the timeline
	markPlanned   = "planned"
	markReply     = "reply"
	markCancelled = "cancelled"
	markYou       = "you" // drawn as planned: the owner's own action
)

var markLabels = map[string]string{markSent: "Sent", markPlanned: "Planned", markReply: "Reply", markCancelled: "Cancelled"}

// markSVG draws one mark centred on (x, y). Only numbers and fixed text go
// into the SVG, so it is safe to pass to a template unescaped.
func markSVG(kind string, x, y float64) string {
	switch kind {
	case markSent:
		return fmt.Sprintf(`<circle cx="%g" cy="%g" r="4.5" style="fill:var(--text)"/>`, x, y)
	case markReply:
		return fmt.Sprintf(`<rect x="%g" y="%g" width="8" height="8" rx="1.5" transform="rotate(45 %g %g)" style="fill:var(--data)"/>`,
			x-4, y-4, x, y)
	case markCancelled:
		return fmt.Sprintf(`<path d="M%g %gl6 6M%g %gl-6 6" style="stroke:var(--faint);stroke-width:1.5;stroke-linecap:round"/>`,
			x-3, y-3, x+3, y-3)
	default: // planned, you
		return fmt.Sprintf(`<circle cx="%g" cy="%g" r="3.75" style="fill:var(--surface);stroke:var(--text);stroke-width:1.5"/>`, x, y)
	}
}

// markIcon is a mark on its own, for legends and timeline rows.
func markIcon(kind string) template.HTML {
	return template.HTML(`<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">` + markSVG(kind, 6, 6) + `</svg>`)
}

type stripMark struct {
	day  int
	kind string
}

// sequenceStrip draws a lead's sequence over stripDays days: one mark per
// email step and per reply, placed by days since the first step. It
// returns the first step's time, and false when the lead has no steps.
func sequenceStrip(msgs []message.Message, width int) (template.HTML, time.Time, bool) {
	var start time.Time
	for _, m := range msgs {
		if t := messageTime(m); m.Direction == "out" && m.StepNo > 0 && (start.IsZero() || t.Before(start)) {
			start = t
		}
	}
	if start.IsZero() {
		return "", time.Time{}, false
	}
	var marks []stripMark
	for _, m := range msgs {
		kind := stripKind(m)
		if kind == "" {
			continue
		}
		day := min(max(int(messageTime(m).Sub(start).Hours()/24), 0), stripDays)
		marks = append(marks, stripMark{day: day, kind: kind})
	}
	slices.SortStableFunc(marks, func(a, b stripMark) int { return a.day - b.day })

	x := func(day int) float64 { return 8 + float64(day*(width-16))/stripDays }
	var labels []string
	var b strings.Builder
	for _, mk := range marks {
		labels = append(labels, fmt.Sprintf("%s day %d", markLabels[mk.kind], mk.day))
		b.WriteString(markSVG(mk.kind, x(mk.day), 10))
	}
	svg := fmt.Sprintf(`<svg width="%d" height="20" viewBox="0 0 %d 20" role="img" aria-label="%s">`+
		`<path d="M%g 10H%g" style="stroke:var(--grid);stroke-width:2;stroke-linecap:round"/>%s</svg>`,
		width, width, strings.Join(labels, ", "), x(0), x(stripDays), b.String())
	return template.HTML(svg), start, true
}

// stripKind is how a message shows on the strip, or "" when it does not.
func stripKind(m message.Message) string {
	switch {
	case m.Direction == "in":
		return markReply
	case m.StepNo == 0:
		return ""
	case m.Status == "sent":
		return markSent
	case m.Status == "cancelled" || m.Status == "rejected" || m.Status == "failed":
		return markCancelled
	default:
		return markPlanned
	}
}

// messageTime is when a message went out or arrived, or for one not sent
// yet, when it is planned to.
func messageTime(m message.Message) time.Time {
	switch {
	case !m.SentAt.IsZero():
		return m.SentAt
	case !m.ScheduledAt.IsZero():
		return m.ScheduledAt
	default:
		return m.CreatedAt
	}
}
