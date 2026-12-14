package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// exportCSV answers agent id's leads file for query, as rows after the header.
func (f *leadsFixture) exportCSV(id, query string) [][]string {
	f.t.Helper()
	rec := get(f.h, leadsURL(id, "/leads.csv"+query))
	if rec.Code != http.StatusOK {
		f.t.Fatalf("GET leads.csv%s: %d %s", query, rec.Code, rec.Body)
	}
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(rows) == 0 {
		f.t.Fatalf("reading leads.csv%s: %d rows, %v", query, len(rows), err)
	}
	return rows[1:]
}

func TestLeadsCSVHoldsTheHeaderAndEveryColumn(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbourdental.example",
		City: "Austin", Country: "US"})
	f.exec(f.a, `UPDATE leads SET score = 80, stage = 'call_booked' WHERE id = ?`, h.ID)
	f.address(f.a, h.ID, "hello@harbourdental.example")
	f.address(f.a, h.ID, "info@harbourdental.example")
	f.verdict(f.a, h.ID, "unsure", "agent", "", `[]`, leadsT0.Add(-3*time.Hour))
	f.verdict(f.a, h.ID, "verified", "owner", "", `[]`, leadsT0.Add(-2*time.Hour))
	for _, m := range []message.Message{
		{Direction: "out", Status: "sent", SentAt: leadsT0.Add(-48 * time.Hour)},
		{Direction: "out", Status: "sent", SentAt: leadsT0.Add(-24 * time.Hour)},
		{Direction: "in", Status: "received", SentAt: leadsT0.Add(-time.Hour)},
		{Direction: "out", Status: "draft"},
	} {
		m.LeadID, m.Subject, m.Body = h.ID, "Hello", "Hello"
		f.addMessage(f.a, m)
	}
	f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery"})

	rec := get(f.h, leadsURL(f.a, "/leads.csv"))
	want := "name,domain,email,city,country,stage,score,verdict,last_contacted\n" +
		"Lakeside Bakery,,,,,found,,,\n" +
		"Harbour Dental Studio,harbourdental.example,hello@harbourdental.example; info@harbourdental.example," +
		"Austin,US,call_booked,80,verified,2026-12-09T11:44:00Z\n"
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("leads.csv = %d\n%s\nwant\n%s", rec.Code, rec.Body, want)
	}
}

func TestLeadsCSVFollowsTheListsFilters(t *testing.T) {
	f := newLeadsFixture(t)
	for _, n := range []leads.NewLead{
		{Name: "Harbour Dental Studio", Website: "https://harbourdental.example", Country: "US", Segment: "A"},
		{Name: "Lakeside Bakery", Website: "https://smile-bread.example", Country: "GB", Segment: "B"},
		{Name: "Northside Plumbing", Website: "https://pipes.example", Country: "US", Segment: "B"},
	} {
		f.addLead(f.a, n)
	}
	f.exec(f.a, `UPDATE leads SET stage = 'contacted' WHERE name = 'Northside Plumbing'`)

	for _, query := range []string{"", "?q=dental", "?q=smile-bread", "?stage=contacted", "?segment=B",
		"?country=US", "?segment=B&country=US", "?stage=won"} {
		var list leadsAnswer
		f.get(leadsURL(f.a, "/leads"+query), &list)
		var file []string
		for _, row := range f.exportCSV(f.a, query) {
			file = append(file, row[0])
		}
		if !slices.Equal(file, list.names()) {
			t.Errorf("%q: the file holds %v, the list %v", query, file, list.names())
		}
	}
}

func TestLeadsCSVHoldsEveryMatchNotOnePage(t *testing.T) {
	f := newLeadsFixture(t)
	for i := range 501 {
		f.addLead(f.a, leads.NewLead{Name: fmt.Sprintf("Lead %03d", i)})
	}

	rows := f.exportCSV(f.a, "?page=2")
	names := map[string]bool{}
	for _, row := range rows {
		names[row[0]] = true
	}
	if len(rows) != 501 || len(names) != 501 {
		t.Errorf("the file holds %d rows, %d different leads; want 501 of each", len(rows), len(names))
	}
}

func TestLeadsCSVNeedsASessionAndIsNotStored(t *testing.T) {
	f := newLeadsFixture(t)
	f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	h := New(Deps{Agents: f.host, Gate: sessionGate, Auth: fakeAuth{}, UI: testUI, Clock: f.clk})
	path := leadsURL(f.a, "/leads.csv")

	if rec := get(h, path); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without a session: %d, want 401", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: "outreach_session", Value: "owner-session"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("with a session: %d %s, want 200", rec.Code, rec.Body)
	}
	for header, want := range map[string]string{"Cache-Control": "no-store",
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="leads.csv"`} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
}

func TestLeadsCSVStaysInItsAgent(t *testing.T) {
	f := newLeadsFixture(t)
	f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/leads.csv", f.a, f.b, "Harbour Dental Studio")
}

func TestACellThatLooksLikeAFormulaIsWrittenAsText(t *testing.T) {
	f := newLeadsFixture(t)
	name := `=HYPERLINK("https://evil.example","Click")`
	f.addLead(f.a, leads.NewLead{Name: name, City: "@Austin"})

	rows := f.exportCSV(f.a, "")
	if len(rows) != 1 || rows[0][0] != "'"+name || rows[0][3] != "'@Austin" {
		t.Errorf("rows %q, want the name and city each after an apostrophe", rows)
	}
	if strings.HasPrefix(rows[0][5], "'") {
		t.Errorf("stage %q starts with an apostrophe", rows[0][5])
	}
}
