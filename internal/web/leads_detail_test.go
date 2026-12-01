package web_test

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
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

func TestLeadShowsItsSignals(t *testing.T) {
	f := newScreenFixture(t)
	nowMs := store.Ms(f.clk.Now())
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO campaigns (name, segment, source, source_config_json,
		channel, countries_json, daily_cap, min_score, status, created_at)
		VALUES ('Austin clinic owners on LinkedIn', 'B', 'posts', '{"phrases":["exam request page cuts off"]}',
		'linkedin', '["US"]', 10, 0, 'active', ?)`, nowMs)
	if err != nil {
		t.Fatalf("inserting campaign: %v", err)
	}
	campID, _ := res.LastInsertId()

	priya := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Priya Nair", City: "Austin", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/priya-nair",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/priya-nair", Published: true}},
	})

	sigStore := signals.New(f.db, f.log, f.clk)
	postURL := "https://linkedin.example/posts/priya-nair-exams-7251"
	records := []signals.Signal{
		{
			LeadID: priya.ID, CampaignID: campID, Channel: "linkedin", Kind: "intent_post",
			URL: postURL, ExternalID: "post-7251", At: t0.Add(-3 * time.Hour),
			Text: `Patients still call because our exam request page cuts off on phones <script>alert(1)</script>`,
		},
		{
			LeadID: priya.ID, CampaignID: campID, Channel: "linkedin", Kind: "comment_reply",
			URL: postURL, ExternalID: "reply-7251", At: t0.Add(-2 * time.Hour),
			Text: "Fixing just the phone request form would be much easier for staff.",
		},
		{
			LeadID: priya.ID, CampaignID: campID, Channel: "linkedin", Kind: "connection_accepted",
			URL: "javascript:alert(1)", ExternalID: "acc-7251", At: t0.Add(-time.Hour),
		},
		{
			LeadID: priya.ID, CampaignID: campID, Channel: "linkedin", Kind: "message",
			ExternalID: "msg-priya-1", At: t0,
			Text: "Could we look at our exam form on Tuesday morning?",
		},
	}
	for _, sg := range records {
		if _, _, err := sigStore.Record(t.Context(), sg); err != nil {
			t.Fatalf("recording %s signal: %v", sg.Kind, err)
		}
	}

	// Store social messages too so timeline and contact cards are checked for handle leaks.
	f.addMessage(t, message.Message{
		LeadID: priya.ID, Channel: "linkedin", Direction: message.DirectionOut,
		Action: "connect", To: "in/priya-nair", Body: "Glad to connect.", Status: message.StatusSent, SentAt: t0.Add(-90 * time.Minute),
	})
	f.addMessage(t, message.Message{
		LeadID: priya.ID, Channel: "linkedin", Direction: message.DirectionIn,
		From: "in/priya-nair", Body: "Could we look at our exam form on Tuesday morning?",
		Status: message.StatusReceived, SentAt: t0, ExternalID: "msg-priya-1", Classification: "interested",
	})

	raw := f.get(t, leadPath(priya.ID))
	if strings.Contains(raw, `<script>alert(1)</script>`) {
		t.Fatalf("signal text was not escaped:\n%s", raw)
	}
	if strings.Contains(raw, "javascript:alert") {
		t.Fatalf("unsafe signal URL rendered:\n%s", raw)
	}

	page := text(raw)
	for _, want := range []string{
		"Signals",
		"4 signals on LinkedIn",
		"Matching post",
		`Matched phrase "exam request page cuts off" in Austin clinic owners on LinkedIn`,
		"Patients still call because our exam request page cuts off on phones <script>alert(1)</script>",
		"Allows a comment on that post, or a connection request",
		"Replied to your comment",
		"Fixing just the phone request form would be much easier for staff.",
		"Allows a connection request whose note names the reply",
		"Accepted your connection request",
		"Allows a LinkedIn message",
		"Sent you a message",
		"Interested",
		"Could we look at our exam form on Tuesday morning?",
		"Allows an answer message",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("lead page lacks %q:\n%s", want, page)
		}
	}

	linkRe := regexp.MustCompile(`<a [^>]*href="` + regexp.QuoteMeta(postURL) + `"[^>]*target="_blank"[^>]*rel="noopener noreferrer"`)
	if !linkRe.MatchString(raw) {
		t.Errorf("lead page lacks new-tab noopener link to %s:\n%s", postURL, raw)
	}

	for _, forbidden := range []string{
		"in/priya-nair", "intent_post", "comment_reply", "connection_accepted", "signal.recorded",
	} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("lead page exposes raw code or handle %q:\n%s", forbidden, page)
		}
	}
}
