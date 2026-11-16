package web_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestLeadPageLabelsLastStageByGoal(t *testing.T) {
	cases := []struct{ goal, want, not string }{
		{"book_calls", "Call booked", "Signed up"},
		{"get_signups", "Signed up", "Call booked"},
	}
	for _, c := range cases {
		t.Run(c.goal, func(t *testing.T) {
			f := newScreenFixture(t)
			if err := f.settings.SetBot(t.Context(), "Example bot", c.goal); err != nil {
				t.Fatalf("SetBot: %v", err)
			}
			l := f.addLead(t, leads.NewLead{Name: "Example Dental", Segment: "A", Country: "US"})
			f.exec(t, `UPDATE leads SET stage = 'call_booked' WHERE id = ?`, l.ID)
			f.record(t, actionlog.Entry{At: t0, Type: actionlog.LeadStageChanged, LeadID: l.ID,
				Detail: map[string]any{"from": "positive", "to": "call_booked", "cause": "test"}})

			body := f.get(t, leadPath(l.ID))

			badge := regexp.MustCompile(`<span class="pill [^"]*">` + c.want + `</span>`)
			if !badge.MatchString(body) {
				t.Errorf("stage badge should read %q:\n%s", c.want, body)
			}
			option := `<option value="call_booked" selected>Stage: ` + c.want + `</option>`
			if !strings.Contains(body, option) {
				t.Errorf("stage drop-down should have %q:\n%s", option, body)
			}
			moved := "Moved to " + strings.ToLower(c.want)
			if page := text(body); !strings.Contains(page, moved) {
				t.Errorf("timeline should say %q:\n%s", moved, page)
			}
			if strings.Contains(strings.ToLower(body), strings.ToLower(c.not)) {
				t.Errorf("with goal %s the page should never say %q:\n%s", c.goal, c.not, body)
			}
		})
	}
}
