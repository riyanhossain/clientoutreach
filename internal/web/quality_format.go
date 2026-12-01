package web

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

func newQualityRate(count, of, maxPer100 int) qualityRate {
	if of < results.ShowRateFrom {
		return qualityRate{Fraction: fmt.Sprintf("%s of %s:", formatInt(count), formatInt(of))}
	}
	r := results.RangeOf(count, of)
	per100Str, rest, _ := strings.Cut(r.Words(), " (")
	qr := qualityRate{
		Enough:   true,
		Per100:   per100Str,
		Likely:   strings.TrimSuffix(rest, ")"),
		Fraction: fmt.Sprintf("%s of %s", formatInt(count), formatInt(of)),
	}
	if maxPer100 > 0 {
		per100 := 100 * float64(count) / float64(of)
		w := min(math.RoundToEven(per100)*100/float64(maxPer100), 100)
		qr.BarWidth = strings.TrimSuffix(fmt.Sprintf("%.1f", w), ".0") + "%"
	}
	return qr
}

func qualityKindLabel(kind string) string {
	switch kind {
	case "sequence":
		return "Email sequences"
	case "reply":
		return "Email replies"
	case "post", "posts":
		return "Weekly social posts"
	case "social":
		return "LinkedIn actions"
	case "spot_check":
		return "Spot checks"
	case "":
		return "Drafts"
	default:
		return kind
	}
}

func qualityPromptLabel(promptID string, version int) string {
	var name string
	switch promptID {
	case "draft.sequence":
		name = "Sequence writer"
	case "inbox.reply":
		name = "Reply writer"
	case "post_batch":
		name = "Weekly post writer"
	case "social.v1", "draft.social":
		name = "Social writer"
	default:
		name = promptID
	}
	switch {
	case name != "" && version > 0:
		return fmt.Sprintf("%s, version %d", name, version)
	case name != "":
		return name
	case version > 0:
		return fmt.Sprintf("Version %d", version)
	default:
		return "No prompt version"
	}
}

func trustedSequenceNote(trustedNames []string) string {
	switch len(trustedNames) {
	case 0:
		return "counted apart"
	case 1:
		return "on " + trustedNames[0]
	default:
		return fmt.Sprintf("across %d trusted campaigns", len(trustedNames))
	}
}

func rowTrustNote(kind string, trusted int, seqNote string) string {
	if kind != "sequence" {
		return "always waits for you"
	}
	if trusted == 0 {
		return "none trusted"
	}
	return seqNote
}

func countOfFmt(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return formatInt(n) + " " + many
}

func formatInt(n int) string {
	s := strconv.Itoa(n)
	neg := ""
	if strings.HasPrefix(s, "-") {
		neg, s = "-", s[1:]
	}
	if len(s) <= 3 {
		return neg + s
	}
	var b strings.Builder
	b.WriteString(neg)
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
