package web_test

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestLeadPageShowsQuotesWithLinks(t *testing.T) {
	f := newScreenFixture(t)
	l := f.addLead(t, leads.NewLead{
		Name:    "Harbour Dental Studio",
		Website: "https://harbourdental.example",
		Segment: "A",
		Country: "US",
		City:    "Austin",
	})
	quotes := []evidence.Quote{
		{LeadID: l.ID, BearsOn: "what", PageURL: "https://harbourdental.example/services",
			Quote: "General, restorative and cosmetic dentistry on South Lamar.", FoundAt: t0},
		{LeadID: l.ID, BearsOn: "who", PageURL: "https://harbourdental.example/about",
			Quote: "Caring for Austin families since 2014.", FoundAt: t0},
		{LeadID: l.ID, BearsOn: "need", PageURL: "https://harbourdental.example/contact",
			Quote: `Please call to book <script>alert(1)</script>`, FoundAt: t0},
	}
	err := store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		for _, q := range quotes {
			if err := evidence.Add(t.Context(), tx, q); err != nil {
				return err
			}
		}
		_, err := f.log.RecordTx(t.Context(), tx, actionlog.Entry{
			Type:   actionlog.EvidenceGathered,
			LeadID: l.ID,
			Detail: map[string]any{"pages": 3, "quotes_kept": 3, "quotes_dropped": 0, "addresses": 1},
		})
		return err
	})
	if err != nil {
		t.Fatalf("storing evidence: %v", err)
	}

	// Lead with quotes only: shows each quote, what it bears on, and a new-tab noopener link, without an empty Site check card.
	raw := f.get(t, leadPath(l.ID))
	if strings.Contains(raw, `<script>alert(1)</script>`) {
		t.Fatalf("quote contains unescaped script:\n%s", raw)
	}
	page := text(raw)
	for _, want := range []string{
		"Evidence from their site",
		"3 quotes",
		"What they do",
		"Who they serve",
		"Visible need",
		"General, restorative and cosmetic dentistry on South Lamar.",
		"Caring for Austin families since 2014.",
		"Please call to book <script>alert(1)</script>",
		"Evidence gathered",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("lead page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "evidence.gathered") {
		t.Errorf("lead page shows raw action type evidence.gathered:\n%s", page)
	}
	if strings.Contains(page, "Not checked yet.") {
		t.Errorf("quotes-only lead should not show unchecked site-check placeholder:\n%s", page)
	}
	for _, u := range []string{
		"https://harbourdental.example/services",
		"https://harbourdental.example/about",
		"https://harbourdental.example/contact",
	} {
		linkRe := regexp.MustCompile(`<a [^>]*href="` + regexp.QuoteMeta(u) + `"[^>]*target="_blank"[^>]*rel="noopener noreferrer"`)
		if !linkRe.MatchString(raw) {
			t.Errorf("lead page lacks new-tab noopener link to %s:\n%s", u, raw)
		}
	}

	// Once site-checked as well, the Site check card stays alongside the evidence card.
	f.exec(t, `INSERT INTO site_checks (lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
		VALUES (?, ?, 'https://harbourdental.example', 200, 5200, ?, '[]')`,
		l.ID, store.Ms(t0), `[{"Code":"not_mobile","Detail":"No viewport tag"}]`)
	both := text(f.get(t, leadPath(l.ID)))
	for _, want := range []string{"Evidence from their site", "Site check", "Not usable on a phone", "No viewport tag"} {
		if !strings.Contains(both, want) {
			t.Errorf("lead page with both evidence and site check lacks %q:\n%s", want, both)
		}
	}
}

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
