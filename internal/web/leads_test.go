package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

var leadRowLink = regexp.MustCompile(`href="/leads/\d+"`)

func TestLeadsListFiltersAndPaginates(t *testing.T) {
	f := newScreenFixture(t)
	for i := range 55 {
		f.addLead(t, leads.NewLead{Name: fmt.Sprintf("Lead %02d", i), Segment: "A", Country: "US"})
	}
	zeta := f.addLead(t, leads.NewLead{Name: "Zeta Bakery", Segment: "B", Country: "GB"})
	if err := f.leads.SetStage(t.Context(), zeta.ID, leads.StageQualified, "manual: test"); err != nil {
		t.Fatalf("moving lead: %v", err)
	}

	for _, c := range []struct {
		path     string
		rows     int
		nextPage string // the next page's link, or "" when there is none
	}{
		{"/leads", 50, "/leads?page=2"},
		{"/leads?page=2", 6, ""},
		{"/leads?stage=qualified", 1, ""},
		{"/leads?segment=B", 1, ""},
		{"/leads?country=GB", 1, ""},
		{"/leads?q=zeta", 1, ""},
		{"/leads?segment=A", 50, "/leads?page=2&amp;segment=A"},
		{"/leads?segment=A&page=2", 5, ""},
	} {
		body := f.get(t, c.path)
		if got := len(leadRowLink.FindAllString(body, -1)); got != c.rows {
			t.Errorf("GET %s: %d rows, want %d", c.path, got, c.rows)
		}
		hasNext := strings.Contains(body, ">Next 50<")
		if hasNext != (c.nextPage != "") || c.nextPage != "" && !strings.Contains(body, `href="`+c.nextPage+`"`) {
			t.Errorf("GET %s: next link wrong, want %q", c.path, c.nextPage)
		}
	}
	if body := f.get(t, "/leads?q=zeta"); !strings.Contains(body, "Zeta Bakery") {
		t.Error("search did not find Zeta Bakery")
	}
}

func TestLeadDetailTimelineOrdersActionsAndMessages(t *testing.T) {
	f := newScreenFixture(t)
	l := f.addLead(t, leads.NewLead{Name: "Harbour Dental"}) // lead.found at t0
	f.clk.Advance(time.Hour)
	f.addMessage(t, message.Message{LeadID: l.ID, Direction: "out", StepNo: 1, Status: "sent", SentAt: f.clk.Now(),
		To: "info@example.com", Subject: "Your booking page", Body: "Hello there."})
	f.clk.Advance(30 * time.Minute)
	// A step still to go is placed when it was drafted, not on its planned day.
	f.addMessage(t, message.Message{LeadID: l.ID, Direction: "out", StepNo: 2, Status: "scheduled",
		ScheduledAt: f.clk.Now().Add(4 * day), To: "info@example.com", Subject: "Following up"})
	f.clk.Advance(30 * time.Minute)
	if err := f.leads.SetStage(t.Context(), l.ID, leads.StageContacted, "sent"); err != nil {
		t.Fatalf("moving lead: %v", err)
	}
	f.clk.Advance(time.Hour)
	f.addMessage(t, message.Message{LeadID: l.ID, Direction: "in", Status: "received",
		From: "dana@example.com", Subject: "Re: Your booking page", Body: "Can we talk on Friday?"})

	body := f.get(t, leadPath(l.ID))

	tl := regexp.MustCompile(`(?s)<div class="tl">.*?</div>`).FindString(body)
	var titles []string
	for _, m := range regexp.MustCompile(`<b>([^<]+)</b>`).FindAllStringSubmatch(tl, -1) {
		titles = append(titles, m[1])
	}
	want := []string{"Reply received", "Moved to contacted", "Step 2 scheduled", "Step 1 sent", "Found"}
	if strings.Join(titles, "|") != strings.Join(want, "|") {
		t.Errorf("timeline = %q, want %q", titles, want)
	}
	if !regexp.MustCompile(`(?s)<details>.*Can we talk on Friday\?.*</details>`).MatchString(tl) {
		t.Errorf("reply body not in a collapsed block:\n%s", tl)
	}
	if !strings.Contains(body, `aria-label="Sent day 0, Reply day 0, Planned day 4"`) {
		t.Errorf("sequence strip missing from:\n%s", body)
	}
}

func TestManualStageMoveRecordsCause(t *testing.T) {
	f := newScreenFixture(t)
	l := f.addLead(t, leads.NewLead{Name: "Harbour Dental"})

	resp := f.postForm(t, leadPath(l.ID)+"/stage", url.Values{"to": {"qualified"}, "note": {"met at a meetup"}})

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != leadPath(l.ID) {
		t.Fatalf("status %d, location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	es, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.LeadStageChanged}, LeadID: l.ID})
	if err != nil || len(es) != 1 {
		t.Fatalf("stage changes = %v, %v", es, err)
	}
	if got := es[0].Detail["cause"]; got != "manual: met at a meetup" {
		t.Errorf("cause = %q", got)
	}
}

func TestLeavingDoNotContactShowsError(t *testing.T) {
	f := newScreenFixture(t)
	l := f.addLead(t, leads.NewLead{Name: "Harbour Dental"})
	if err := f.leads.SetStage(t.Context(), l.ID, leads.StageDoNotContact, "manual: asked us to stop"); err != nil {
		t.Fatalf("moving lead: %v", err)
	}

	resp := f.postForm(t, leadPath(l.ID)+"/stage", url.Values{"to": {"found"}})

	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !regexp.MustCompile(`role="alert"[^>]*>[^<]*illegal stage change`).MatchString(body) {
		t.Errorf("status %d, no error beside the control in:\n%s", resp.StatusCode, body)
	}
	if got, _ := f.leads.Get(t.Context(), l.ID); got.Stage != leads.StageDoNotContact {
		t.Errorf("stage = %s, want do_not_contact", got.Stage)
	}
}

func TestAddLeadByHand(t *testing.T) {
	cases := []struct {
		name    string
		form    url.Values
		wantRef string
	}{
		{"with email", url.Values{"name": {"Acme Dental"}, "website": {"https://acme.example"}, "email": {"Info@Acme.example"},
			"country": {"us"}, "city": {"Austin"}, "segment": {"A"}}, "info@acme.example"},
		{"with website", url.Values{"name": {"Corner Shop"}, "website": {"https://www.corner.example/about"}}, "corner.example"},
		{"name only", url.Values{"name": {"  Corner Bakery "}}, "corner bakery"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newScreenFixture(t)

			resp := f.postForm(t, "/leads", c.form)

			if resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("status %d:\n%s", resp.StatusCode, readBody(t, resp))
			}
			ls, err := f.leads.List(t.Context(), leads.Filter{})
			if err != nil || len(ls) != 1 {
				t.Fatalf("leads = %v, %v", ls, err)
			}
			l := ls[0]
			if l.Source != "manual" || l.SourceRef != c.wantRef || resp.Header.Get("Location") != leadPath(l.ID) {
				t.Errorf("source %q/%q, location %q", l.Source, l.SourceRef, resp.Header.Get("Location"))
			}
		})
	}
}

func TestAddLeadNeedsName(t *testing.T) {
	f := newScreenFixture(t)

	resp := f.postForm(t, "/leads", url.Values{"website": {"https://acme.example"}})

	if body := readBody(t, resp); !strings.Contains(body, "A lead needs a name.") {
		t.Errorf("status %d, no error in:\n%s", resp.StatusCode, body)
	}
	if ls, _ := f.leads.List(t.Context(), leads.Filter{}); len(ls) != 0 {
		t.Errorf("a lead was added: %v", ls)
	}
}

func TestCSVImportShowsSkippedRows(t *testing.T) {
	f := newScreenFixture(t)
	csv := "name,website,email\n" +
		"Acme Dental,https://acme.example,info@acme.example\n" +
		",https://nameless.example,\n" +
		"Acme Dental again,,info@acme.example\n"

	body := readBody(t, f.postFile(t, "/leads/import", []byte(csv)))

	for _, want := range []string{"1 created", "1 merged", "1 skipped", "Line 3", "name is empty"} {
		if !strings.Contains(body, want) {
			t.Errorf("import result lacks %q:\n%s", want, body)
		}
	}
}

func TestCSVImportRejectsOversizeUpload(t *testing.T) {
	row := "Acme Dental,https://acme.example,info@acme.example\n"
	// Just over the limit is caught by the file's size; far over it, the
	// request body is cut off before the file is read whole.
	for _, sizeBytes := range []int{5<<20 + 1, 7 << 20} {
		t.Run(fmt.Sprint(sizeBytes), func(t *testing.T) {
			f := newScreenFixture(t)
			csv := "name,website,email\n" + strings.Repeat(row, sizeBytes/len(row)+1)

			body := readBody(t, f.postFile(t, "/leads/import", []byte(csv)))

			if !strings.Contains(body, "larger than 5 MB") {
				t.Errorf("no size error in:\n%s", body)
			}
			if ls, _ := f.leads.List(t.Context(), leads.Filter{}); len(ls) != 0 {
				t.Errorf("leads were imported: %d", len(ls))
			}
		})
	}
}

func TestLeadTextIsEscaped(t *testing.T) {
	f := newScreenFixture(t)
	const name = `<img src=x onerror=alert(1)>`
	l := f.addLead(t, leads.NewLead{Name: name, Segment: "<i>seg</i>"})
	if err := f.leads.SetScore(t.Context(), l.ID, 80, "<script>reason</script>"); err != nil {
		t.Fatalf("scoring: %v", err)
	}
	f.addMessage(t, message.Message{LeadID: l.ID, Direction: "in", Status: "received", Body: "<script>body</script>"})
	f.exec(t, `INSERT INTO site_checks (lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
		VALUES (?, ?, 'https://example.com', 200, 900, ?, '[]')`,
		l.ID, store.Ms(t0), `[{"Code":"slow","Detail":"<script>finding</script>"}]`)

	for _, path := range []string{"/leads", leadPath(l.ID)} {
		body := f.get(t, path)
		if strings.Contains(body, "<img src=x") || strings.Contains(body, "<script>") || strings.Contains(body, "<i>seg") {
			t.Errorf("GET %s has unescaped lead text:\n%s", path, body)
		}
		if !strings.Contains(body, "&lt;img src=x onerror=alert(1)&gt;") {
			t.Errorf("GET %s lacks the escaped name", path)
		}
	}
	if body := f.get(t, leadPath(l.ID)); !strings.Contains(body, "&lt;script&gt;finding&lt;/script&gt;") {
		t.Error("site finding not shown escaped")
	}
}

func TestGoalLabelsLastStage(t *testing.T) {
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

			page := text(f.get(t, "/leads"))

			if !strings.Contains(page, c.want) || strings.Contains(page, c.not) {
				t.Errorf("with goal %s the last stage should read %q, never %q:\n%s", c.goal, c.want, c.not, page)
			}
		})
	}
}
