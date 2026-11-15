package sitecheck_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

type jobEnv struct {
	db      *sql.DB
	leads   *leads.Service
	log     *actionlog.Log
	queue   *jobs.Queue
	handler jobs.Handler
}

// newJobEnv returns a sitecheck.run handler whose checker sees bakery.example
// serving the bakery pages over plain http.
func newJobEnv(t *testing.T) jobEnv {
	t.Helper()
	plain := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, bakeryHome)
		case "/kontakt":
			io.WriteString(w, bakeryContact)
		default:
			http.NotFound(w, r)
		}
	})
	ck, c := newChecker(serveSite(t, "bakery.example", nil, plain))
	db := storetest.New(t)
	l := actionlog.New(db, c)
	ld := leads.New(db, l, c)
	q := jobs.New(db, c, l)
	return jobEnv{db: db, leads: ld, log: l, queue: q, handler: sitecheck.NewHandler(db, ck, ld, q, l, c)}
}

func (e jobEnv) addLead(t *testing.T, ref, website string, ids ...leads.Identity) leads.Lead {
	t.Helper()
	l, _, err := e.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "business", Name: "Bakery " + ref, Website: website, Segment: "A",
		Source: "test", SourceRef: ref, Identities: ids,
	})
	if err != nil {
		t.Fatalf("adding lead: %v", err)
	}
	return l
}

func (e jobEnv) run(t *testing.T, leadID int64) error {
	t.Helper()
	return e.handler(t.Context(), json.RawMessage(fmt.Sprintf(`{"lead_id":%d}`, leadID)))
}

func (e jobEnv) emails(t *testing.T, leadID int64) []string {
	t.Helper()
	ids, err := e.leads.Identities(t.Context(), leadID)
	if err != nil {
		t.Fatalf("listing identities: %v", err)
	}
	out := []string{}
	for _, i := range ids {
		if i.Channel == "email" && i.Kind == "email" && i.Published {
			out = append(out, i.Normalized)
		}
	}
	return out
}

func TestJobStoresCheckAddsIdentitiesAndEnqueuesScore(t *testing.T) {
	e := newJobEnv(t)
	lead := e.addLead(t, "1", "http://bakery.example")

	if err := e.run(t, lead.ID); err != nil {
		t.Fatalf("run: %v", err)
	}

	r, ok, err := sitecheck.Latest(t.Context(), e.db, lead.ID)
	if err != nil || !ok {
		t.Fatalf("Latest = ok %v, err %v; want the stored check", ok, err)
	}
	if r.FinalURL != "http://bakery.example/" || r.Status != 200 || !slices.Equal(codes(r.Findings), []string{sitecheck.NoHTTPS}) {
		t.Errorf("stored check = %+v, want the bakery page with no_https", r)
	}
	wantEmails := []string{"info@bakery.example", "owner.bakery@gmail.com", "orders@bakery.example"}
	if !slices.Equal(r.Emails, wantEmails) {
		t.Errorf("stored emails = %v, want %v", r.Emails, wantEmails)
	}
	if got := e.emails(t, lead.ID); !slices.Equal(got, wantEmails) {
		t.Errorf("published email identities = %v, want %v", got, wantEmails)
	}

	done, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SitecheckDone}})
	if err != nil || len(done) != 1 || done[0].LeadID != lead.ID {
		t.Fatalf("sitecheck.done actions = %+v (err %v), want one for the lead", done, err)
	}
	if got := fmt.Sprint(done[0].Detail["findings"]); got != "[no_https]" {
		t.Errorf("sitecheck.done findings = %s, want [no_https]", got)
	}

	var kind, payload string
	err = e.db.QueryRowContext(t.Context(), `SELECT kind, payload_json FROM jobs WHERE dedupe_key = ?`,
		fmt.Sprintf("score:%d", lead.ID)).Scan(&kind, &payload)
	if err != nil || kind != "lead.score" || payload != fmt.Sprintf(`{"lead_id":%d}`, lead.ID) {
		t.Errorf("score job = %q %s (err %v), want lead.score for the lead", kind, payload, err)
	}
}

func TestJobRunTwiceKeepsOneScoreJobAndNewestCheck(t *testing.T) {
	e := newJobEnv(t)
	lead := e.addLead(t, "1", "http://bakery.example")

	for range 2 {
		if err := e.run(t, lead.ID); err != nil {
			t.Fatalf("run: %v", err)
		}
	}

	var scoreJobs int
	if err := e.db.QueryRowContext(t.Context(), `SELECT count(*) FROM jobs WHERE kind = 'lead.score'`).Scan(&scoreJobs); err != nil {
		t.Fatal(err)
	}
	if scoreJobs != 1 {
		t.Errorf("lead.score jobs = %d, want 1", scoreJobs)
	}
	if got := e.emails(t, lead.ID); len(got) != 3 {
		t.Errorf("email identities = %v, want the three addresses once", got)
	}
}

func TestJobSkipsIdentityOwnedByAnotherLead(t *testing.T) {
	e := newJobEnv(t)
	other := e.addLead(t, "2", "", leads.Identity{Channel: "email", Kind: "email", Value: "owner.bakery@gmail.com"})
	lead := e.addLead(t, "1", "http://bakery.example")

	if err := e.run(t, lead.ID); err != nil {
		t.Fatalf("run: %v", err)
	}

	if got, want := e.emails(t, lead.ID), []string{"info@bakery.example", "orders@bakery.example"}; !slices.Equal(got, want) {
		t.Errorf("lead's email identities = %v, want %v", got, want)
	}
	ids, err := e.leads.Identities(t.Context(), other.ID)
	if err != nil || len(ids) != 1 || ids[0].Normalized != "owner.bakery@gmail.com" {
		t.Errorf("other lead's identities = %+v (err %v), want its address kept", ids, err)
	}
}

func TestJobForLeadWithoutWebsiteIsPermanent(t *testing.T) {
	e := newJobEnv(t)
	lead := e.addLead(t, "1", "")
	e.queue.Register("sitecheck.run", e.handler)
	id, err := e.queue.Enqueue(t.Context(), "sitecheck.run", map[string]int64{"lead_id": lead.ID})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.queue.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}

	var status string
	if err := e.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "dead" {
		t.Errorf("job status = %q, want dead without retries", status)
	}
}

func TestLatestWithoutCheckIsNotFound(t *testing.T) {
	e := newJobEnv(t)
	lead := e.addLead(t, "1", "http://bakery.example")

	if _, ok, err := sitecheck.Latest(t.Context(), e.db, lead.ID); ok || err != nil {
		t.Errorf("Latest = ok %v, err %v; want not found", ok, err)
	}
}
