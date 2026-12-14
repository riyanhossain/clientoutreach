package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// noteSave posts text as a note on lead leadID through agent id's path.
func noteSave(f *leadsFixture, id string, leadID int64, text string) *httptest.ResponseRecorder {
	f.t.Helper()
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		f.t.Fatalf("encoding the note: %v", err)
	}
	return f.post(leadsURL(id, fmt.Sprintf("/leads/%d/notes", leadID)), "application/json", string(body))
}

// noteCount is the number of lead.noted rows in agent id.
func noteCount(f *leadsFixture, id string) int {
	f.t.Helper()
	es, err := f.svc(id).Log.List(f.t.Context(), actionlog.Filter{Types: []string{actionlog.LeadNoted}})
	if err != nil {
		f.t.Fatalf("listing notes: %v", err)
	}
	return len(es)
}

func TestANoteAppearsOnTheLeadsTimeline(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})

	if rec := noteSave(f, f.a, l.ID, "  Called them.\r\nThey asked for a price.\r\n "); rec.Code != http.StatusCreated {
		t.Fatalf("saving a note = %d %s, want 201", rec.Code, rec.Body)
	}

	var got struct{ Timeline []timelineEntry }
	f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", l.ID)), &got)
	if len(got.Timeline) == 0 {
		t.Fatal("the timeline is empty")
	}
	if e := got.Timeline[0]; e.Title != "You noted" || e.Note != "Called them.\nThey asked for a price." || e.Mark != markYou {
		t.Errorf("newest entry = %+v, want \"You noted\" with the trimmed text and the owner's mark", e)
	}
}

func TestANoteIsRefusedWhenEmptyOrOver2000Characters(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})

	for name, text := range map[string]string{"empty": "", "spaces": " \r\n\t ", "2001": strings.Repeat("a", 2001)} {
		rec := noteSave(f, f.a, l.ID, text)
		var body errorBody
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d %s, want 422", name, rec.Code, rec.Body)
		} else if apitest.JSON(t, rec, &body); body.Error.Fields["text"] == "" {
			t.Errorf("%s: no field error on text: %s", name, rec.Body)
		}
	}
	if n := noteCount(f, f.a); n != 0 {
		t.Fatalf("%d notes kept after refusals, want 0", n)
	}
	if rec := noteSave(f, f.a, l.ID, strings.Repeat("é", 1999)+"a"); rec.Code != http.StatusCreated {
		t.Errorf("2,000 characters = %d %s, want 201", rec.Code, rec.Body)
	}
}

func TestANoteForNoSuchLeadAnswers404(t *testing.T) {
	f := newLeadsFixture(t)

	for _, lid := range []string{"999", "x1"} {
		rec := f.post(leadsURL(f.a, "/leads/"+lid+"/notes"), "application/json", `{"text":"Called them."}`)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "no_such_lead") {
			t.Errorf("a note on lead %s = %d %s, want 404 no_such_lead", lid, rec.Code, rec.Body)
		}
	}
	if n := noteCount(f, f.a); n != 0 {
		t.Errorf("%d notes kept, want 0", n)
	}
}

func TestNotesStayInTheirAgent(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	other := f.addLead(f.b, leads.NewLead{Name: "Lakeside Bakery"}) // B's lead with the same ID is its own
	if other.ID != l.ID {
		t.Fatalf("B's lead is %d, want the same ID as A's %d", other.ID, l.ID)
	}

	if rec := noteSave(f, f.b, l.ID, "Spoke to the baker."); rec.Code != http.StatusCreated {
		t.Fatalf("B's note = %d %s, want 201", rec.Code, rec.Body)
	}
	if noteSave(f, f.a, l.ID, "Spoke to the dentist.").Code != http.StatusCreated {
		t.Fatal("A's note was refused")
	}

	apitest.CrossAgent(t, f.h, fmt.Sprintf("/api/agents/{id}/leads/%d", l.ID), f.a, f.b, "Spoke to the dentist.")
	if n := noteCount(f, f.a); n != 1 {
		t.Errorf("A has %d notes, want its own one", n)
	}
	if body := get(f.h, leadsURL(f.a, fmt.Sprintf("/leads/%d", l.ID))).Body.String(); strings.Contains(body, "baker") {
		t.Errorf("A's lead shows B's note: %s", body)
	}
}

func TestTheNoteTextIsNeverLogged(t *testing.T) {
	var logged bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	const secret = "Quoted them 4200 for the redesign"

	saves := []struct {
		lid  int64
		text string
		want int
	}{
		{l.ID, secret, http.StatusCreated},
		{l.ID, secret + strings.Repeat(".", 2000), http.StatusUnprocessableEntity},
		{999, secret, http.StatusNotFound},
	}
	for _, s := range saves {
		if rec := noteSave(f, f.a, s.lid, s.text); rec.Code != s.want {
			t.Fatalf("saving on lead %d = %d %s, want %d", s.lid, rec.Code, rec.Body, s.want)
		}
	}
	// A store that is gone makes the handler log its error.
	f.svc(f.a).DB.Close()
	if rec := noteSave(f, f.a, l.ID, secret); rec.Code != http.StatusInternalServerError {
		t.Fatalf("saving with the database closed = %d, want 500", rec.Code)
	}

	if !strings.Contains(logged.String(), "api request failed") {
		t.Fatalf("the failed save logged nothing, so this check proves nothing: %q", logged.String())
	}
	if strings.Contains(logged.String(), "4200") {
		t.Errorf("the log holds the note's text: %s", logged.String())
	}
}
