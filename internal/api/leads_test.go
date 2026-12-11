package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// leadsAnswer is the part of GET .../leads the tests read.
type leadsAnswer struct {
	Summary struct{ Total, Qualified, Contacted, Replied int }
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Stages  []struct{ Value, Label string }
	Leads   []struct {
		ID                  int64
		Name, Domain, Stage string
		StageLabel          string `json:"stage_label"`
		Score               *int
		Contact             struct {
			Contactable bool
			Reason      string
		}
	}
}

func (a leadsAnswer) names() []string {
	var out []string
	for _, l := range a.Leads {
		out = append(out, l.Name)
	}
	return out
}

func TestLeadsSearchByNameOrDomain(t *testing.T) {
	f := newLeadsFixture(t)
	f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbourdental.example"})
	f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery", Website: "https://smile-bread.example"})
	f.addLead(f.a, leads.NewLead{Name: "Northside Plumbing", Website: "https://pipes.example"})

	for q, want := range map[string]string{"dental": "Harbour Dental Studio", "smile-bread": "Lakeside Bakery"} {
		var got leadsAnswer
		f.get(leadsURL(f.a, "/leads?q="+q), &got)
		if names := got.names(); len(names) != 1 || names[0] != want || got.Total != 1 {
			t.Errorf("q=%s: leads %v, total %d; want only %q", q, names, got.Total, want)
		}
	}
}

func TestLeadsPageOf50WithTotal(t *testing.T) {
	f := newLeadsFixture(t)
	for i := range 51 {
		f.addLead(f.a, leads.NewLead{Name: fmt.Sprintf("Example Dental %02d", i)})
	}
	f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery"})

	var first, second leadsAnswer
	f.get(leadsURL(f.a, "/leads?q=dental"), &first)
	f.get(leadsURL(f.a, "/leads?q=dental&page=2"), &second)

	if len(first.Leads) != 50 || first.Total != 51 || first.Page != 1 || first.PerPage != 50 {
		t.Errorf("page 1: %d leads, total %d, page %d of %d; want 50, 51, 1, 50",
			len(first.Leads), first.Total, first.Page, first.PerPage)
	}
	if len(second.Leads) != 1 || second.Total != 51 || second.Leads[0].Name != "Example Dental 00" {
		t.Errorf("page 2: %v, total %d; want the oldest dental lead, total 51", second.names(), second.Total)
	}
	if first.Summary.Total != 52 {
		t.Errorf("summary total %d, want every lead: 52", first.Summary.Total)
	}
}

func TestLeadsFilterByStageNamesTheLastStageByGoal(t *testing.T) {
	f := newLeadsFixture(t)
	if err := f.svc(f.a).Settings.SetBot(t.Context(), "Example agent", "get_signups"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery"})
	f.exec(f.a, `UPDATE leads SET stage = 'call_booked' WHERE id = ?`, l.ID)

	var got leadsAnswer
	f.get(leadsURL(f.a, "/leads?stage=call_booked"), &got)

	if len(got.Leads) != 1 || got.Leads[0].StageLabel != "Signed up" {
		t.Errorf("stage filter = %+v, want Harbour Dental Studio labelled Signed up", got.Leads)
	}
	if n := len(got.Stages); n != 10 || got.Stages[5].Label != "Signed up" {
		t.Errorf("stages = %+v, want all 10 with call_booked named Signed up", got.Stages)
	}
}

func TestAddLeadStoresItByHand(t *testing.T) {
	f := newLeadsFixture(t)
	rec := f.post(leadsURL(f.a, "/leads"), "application/json",
		`{"name":"Harbour Dental Studio","website":"https://harbourdental.example","email":"info@harbourdental.example","country":"US","city":"Austin","segment":"A"}`)
	var added struct{ ID int64 }
	apitest.JSON(t, rec, &added)
	if rec.Code != http.StatusCreated || added.ID == 0 {
		t.Fatalf("POST leads = %d %s, want 201 with the new lead's id", rec.Code, rec.Body)
	}
	l, err := f.svc(f.a).Leads.Get(t.Context(), added.ID)
	if err != nil || l.Source != "manual" || l.Domain != "harbourdental.example" || l.City != "Austin" {
		t.Errorf("stored lead = %+v, %v; want a manual lead at harbourdental.example in Austin", l, err)
	}
	ids, _ := f.svc(f.a).Leads.Identities(t.Context(), added.ID)
	if len(ids) != 1 || ids[0].Value != "info@harbourdental.example" {
		t.Errorf("identities = %+v, want the email", ids)
	}
}

func TestAddLeadRefusesWhatTheFormCannotStore(t *testing.T) {
	f := newLeadsFixture(t)
	for body, field := range map[string]string{
		`{"name":"  "}`: "name",
		`{"name":"Harbour Dental","country":"USA"}`: "country",
		`{"name":"Harbour Dental","email":"nope"}`:  "email",
	} {
		rec := f.post(leadsURL(f.a, "/leads"), "application/json", body)
		var got errorBody
		apitest.JSON(t, rec, &got)
		if rec.Code != http.StatusUnprocessableEntity || got.Error.Fields[field] == "" {
			t.Errorf("POST %s = %d %+v, want 422 naming %s", body, rec.Code, got.Error, field)
		}
	}
}

func TestImportAsToday(t *testing.T) {
	f := newLeadsFixture(t)
	f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbourdental.example"})
	csv := "name,website,email,country\n" +
		"Harbour Dental Studio,https://harbourdental.example,,US\n" +
		"Lakeside Bakery,https://lakeside.example,,US\n" +
		"No Address Cafe,,,US\n"

	rec := f.post(leadsURL(f.a, "/leads/import"), "text/csv", csv)
	var got struct {
		Created, Merged, Skipped int
		Errors                   []struct {
			Line    int
			Message string
		}
		Problem string
	}
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK || got.Created != 1 || got.Merged != 1 || got.Skipped != 1 || got.Problem != "" {
		t.Fatalf("import = %d %+v, want 1 created, 1 merged, 1 skipped", rec.Code, got)
	}
	if len(got.Errors) != 1 || got.Errors[0].Line != 4 || !strings.Contains(got.Errors[0].Message, "email or a website") {
		t.Errorf("skipped rows = %+v, want line 4 without an email or a website", got.Errors)
	}

	rec = f.post(leadsURL(f.a, "/leads/import"), "text/csv", "website\nhttps://a.example\n")
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK || got.Problem != "importing leads: the header row has no name column" {
		t.Errorf("a file without a name column = %d %+v, want its reason", rec.Code, got)
	}
}

func TestImportRefusesAnEmptyOrOversizedFile(t *testing.T) {
	f := newLeadsFixture(t)
	for name, body := range map[string]string{"empty": "", "over 5 MB": strings.Repeat("x", 5<<20+1)} {
		rec := f.post(leadsURL(f.a, "/leads/import"), "text/csv", body)
		var got errorBody
		apitest.JSON(t, rec, &got)
		if rec.Code != http.StatusUnprocessableEntity || got.Error.Fields["file"] == "" {
			t.Errorf("%s file = %d %+v, want 422 naming the file", name, rec.Code, got.Error)
		}
	}
}

func TestStageChangeAsToday(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	path := leadsURL(f.a, fmt.Sprintf("/leads/%d/stage", l.ID))

	rec := f.post(path, "application/json", `{"to":"won","note":"signed the quote"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("moving to won = %d %s, want 200", rec.Code, rec.Body)
	}
	got, _ := f.svc(f.a).Leads.Get(t.Context(), l.ID)
	if got.Stage != leads.StageWon {
		t.Errorf("stage = %s, want won", got.Stage)
	}
	es, err := f.svc(f.a).Log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.LeadStageChanged}, LeadID: l.ID})
	if err != nil || len(es) != 1 || es[0].Detail["cause"] != "manual: signed the quote" {
		t.Errorf("stage changes = %+v, %v; want one with the owner's note as its cause", es, err)
	}

	rec = f.post(path, "application/json", `{"to":"somewhere"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown stage = %d, want 422", rec.Code)
	}
	f.post(path, "application/json", `{"to":"do_not_contact"}`)
	rec = f.post(path, "application/json", `{"to":"found"}`)
	var refused errorBody
	apitest.JSON(t, rec, &refused)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(refused.Error.Fields["to"], "illegal stage change") {
		t.Errorf("leaving do_not_contact = %d %+v, want 422 with the pipeline's reason", rec.Code, refused.Error)
	}
	if rec := f.post(leadsURL(f.a, "/leads/999/stage"), "application/json", `{"to":"won"}`); rec.Code != http.StatusNotFound {
		t.Errorf("a missing lead = %d, want 404", rec.Code)
	}
}

func TestLeadsListStaysInItsAgent(t *testing.T) {
	f := newLeadsFixture(t)
	f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/leads", f.a, f.b, "Harbour Dental Studio")
}

func TestLeadWritesStayInTheirAgent(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})

	rec := f.post(leadsURL(f.b, fmt.Sprintf("/leads/%d/stage", l.ID)), "application/json", `{"to":"won"}`)
	f.post(leadsURL(f.b, "/leads"), "application/json", `{"name":"Lakeside Bakery"}`)
	f.post(leadsURL(f.b, "/leads/import"), "text/csv", "name,website\nNorthside Plumbing,https://pipes.example\n")

	if rec.Code != http.StatusNotFound {
		t.Errorf("B moving A's lead id = %d, want 404 (B has no such lead)", rec.Code)
	}
	if n, _ := f.svc(f.a).Leads.Count(t.Context(), leads.Filter{}); n != 1 {
		t.Errorf("agent A has %d leads after B's writes, want 1", n)
	}
	if got, _ := f.svc(f.a).Leads.Get(t.Context(), l.ID); got.Stage != leads.StageFound {
		t.Errorf("A's lead is %s after B's stage move, want found", got.Stage)
	}
	if n, _ := f.svc(f.b).Leads.Count(t.Context(), leads.Filter{}); n != 2 {
		t.Errorf("agent B has %d leads, want its 2", n)
	}
}

func TestImportedLeadWithAWebsiteIsSiteCheckedWithNoClick(t *testing.T) {
	f := newLeadsFixture(t)
	old := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbourdental.example"})
	csv := "name,website,email\n" +
		"Harbour Dental Studio,https://harbourdental.example,\n" +
		"Lakeside Bakery,https://lakeside.example,\n" +
		"Northside Plumbing,https://pipes.example,owner@pipes.example\n"

	if rec := f.post(leadsURL(f.a, "/leads/import"), "text/csv", csv); rec.Code != http.StatusOK {
		t.Fatalf("import = %d %s, want 200", rec.Code, rec.Body)
	}

	want := []string{fmt.Sprintf("sitecheck:%d", f.leadNamed(f.a, "Lakeside Bakery").ID),
		fmt.Sprintf("sitecheck:%d", f.leadNamed(f.a, "Northside Plumbing").ID)}
	if got := f.queued(f.a, "sitecheck.run"); !slices.Equal(got, want) {
		t.Errorf("site checks queued = %v, want %v: each new lead, not lead %d it merged into", got, want, old.ID)
	}
}

func TestHandAddedLeadWithAWebsiteIsSiteCheckedWithNoClick(t *testing.T) {
	f := newLeadsFixture(t)
	rec := f.post(leadsURL(f.a, "/leads"), "application/json",
		`{"name":"Harbour Dental Studio","website":"https://harbourdental.example"}`)
	var added struct{ ID int64 }
	apitest.JSON(t, rec, &added)

	if got, want := f.queued(f.a, "sitecheck.run"), []string{fmt.Sprintf("sitecheck:%d", added.ID)}; !slices.Equal(got, want) {
		t.Errorf("site checks queued = %v, want %v", got, want)
	}
}

// Scoring disqualifies a lead whose site was never checked, so a lead with no
// website gets no job and waits at found for the owner.
func TestALeadWithNoWebsiteIsNotSiteChecked(t *testing.T) {
	f := newLeadsFixture(t)
	f.post(leadsURL(f.a, "/leads"), "application/json", `{"name":"Harbour Dental Studio","email":"owner@harbourdental.example"}`)
	f.post(leadsURL(f.a, "/leads/import"), "text/csv", "name,email\nLakeside Bakery,owner@lakeside.example\n")

	for _, kind := range []string{"sitecheck.run", "lead.score"} {
		if got := f.queued(f.a, kind); len(got) != 0 {
			t.Errorf("%s jobs = %v, want none for leads with no website", kind, got)
		}
	}
	for _, name := range []string{"Harbour Dental Studio", "Lakeside Bakery"} {
		if l := f.leadNamed(f.a, name); l.Stage != leads.StageFound {
			t.Errorf("%s is %s, want found", name, l.Stage)
		}
	}
}

func TestLeadsListCarriesEachLeadsContactReason(t *testing.T) {
	cases := map[string]struct {
		address, suppressed string
		contactable         bool
		reason              string
	}{
		"an attended address at a domain that receives mail": {address: "owner@live.example.com", contactable: true},
		"an address on the do-not-contact list": {address: "owner@live.example.com", suppressed: "owner@live.example.com",
			reason: "do_not_contact"},
		"no email address":                           {reason: "no_address"},
		"only an address no person reads":            {address: "noreply@live.example.com", reason: "unattended_address"},
		"an address at a domain with no mail server": {address: "owner@dead.example.com", reason: "no_mail_server"},
		"an address at a domain not checked yet":     {address: "owner@new.example.com", reason: "not_checked"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newLeadsFixture(t)
			f.exec(f.a, `INSERT INTO recipient_domains (domain, receives_mail, checked_at) VALUES
				('live.example.com', 1, ?), ('dead.example.com', 0, ?)`, store.Ms(leadsT0), store.Ms(leadsT0))
			l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
			if c.address != "" {
				f.address(f.a, l.ID, c.address)
			}
			if c.suppressed != "" {
				err := f.svc(f.a).Guard.Suppress(t.Context(), safety.Suppression{Kind: "email", Value: c.suppressed, Reason: "stop"})
				if err != nil {
					t.Fatalf("suppressing: %v", err)
				}
			}

			var got leadsAnswer
			f.get(leadsURL(f.a, "/leads"), &got)
			if len(got.Leads) != 1 {
				t.Fatalf("leads = %v, want the one", got.names())
			}
			if ct := got.Leads[0].Contact; ct.Contactable != c.contactable || ct.Reason != c.reason {
				t.Errorf("contact = %+v, want contactable %v, reason %q", ct, c.contactable, c.reason)
			}
		})
	}
}

func TestImportAnswerNamesEachDroppedAddress(t *testing.T) {
	f := newLeadsFixture(t)
	csv := "name,website,email\n" +
		"Harbour Dental Studio,https://harbourdental.example,noreply@harbourdental.example\n" +
		"Lakeside Bakery,https://lakeside.example,owner@lakeside.example\n" +
		"Northside Plumbing,https://pipes.example,jobs@pipes.example\n"

	rec := f.post(leadsURL(f.a, "/leads/import"), "text/csv", csv)
	var got struct {
		Created, Skipped int
		Errors           []struct {
			Line    int
			Message string
		}
	}
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK || got.Created != 3 || got.Skipped != 0 {
		t.Fatalf("import = %d %+v, want 3 created and none skipped", rec.Code, got)
	}
	want := map[int]string{2: "noreply@harbourdental.example", 4: "jobs@pipes.example"}
	if len(got.Errors) != len(want) {
		t.Fatalf("row messages = %+v, want one for each dropped address", got.Errors)
	}
	for _, e := range got.Errors {
		if !strings.Contains(e.Message, want[e.Line]) || want[e.Line] == "" {
			t.Errorf("line %d says %q, want it to name %q", e.Line, e.Message, want[e.Line])
		}
	}
}

func TestMovingALeadToQualifiedByHandRecordsTheOwnersVerdict(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})

	rec := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/stage", l.ID)), "application/json",
		`{"to":"qualified","note":"met them at the fair"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("moving to qualified = %d %s, want 200", rec.Code, rec.Body)
	}

	v, ok, err := f.svc(f.a).Verify.Latest(t.Context(), l.ID)
	if err != nil || !ok || v.Verdict != verify.Verified || v.DecidedBy != "owner" || v.Reason != "met them at the fair" {
		t.Errorf("verdict = %+v, %v, %v; want the owner's verified, with the note", v, ok, err)
	}
	if got, _ := f.svc(f.a).Leads.Get(t.Context(), l.ID); got.Stage != leads.StageQualified {
		t.Errorf("stage = %s, want qualified", got.Stage)
	}
}

func TestLeadChecksStayInTheirAgent(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})

	f.post(leadsURL(f.b, fmt.Sprintf("/leads/%d/stage", l.ID)), "application/json", `{"to":"qualified"}`)
	f.post(leadsURL(f.b, "/leads"), "application/json", `{"name":"Lakeside Bakery","website":"https://lakeside.example"}`)
	f.post(leadsURL(f.b, "/leads/import"), "text/csv", "name,website\nNorthside Plumbing,https://pipes.example\n")

	if a, b := f.queued(f.a, "sitecheck.run"), f.queued(f.b, "sitecheck.run"); len(a) != 0 || len(b) != 2 {
		t.Errorf("site checks: A %v, B %v; want none in A and B's 2 in B", a, b)
	}
	if _, ok, _ := f.svc(f.a).Verify.Latest(t.Context(), l.ID); ok {
		t.Error("A's lead has a verdict after B moved its id to qualified, want none")
	}
}
