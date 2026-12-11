package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

func TestWithNoURLNoClientIsBuiltAndVerificationRuns(t *testing.T) {
	s := newSearcher("")
	if s != nil {
		t.Fatalf("with no URL newSearcher built %T, want none", s)
	}

	dir := t.TempDir()
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "registry.db"), clock.Real{})
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	a, err := app.Build(t.Context(), config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"), Registry: fleetclient.Local(fleetclient.LocalDeps{Registry: reg}, "agent-1")},
		app.Options{Clock: clock.Real{}, Searcher: s,
			Model:  llmtest.NewFake(`{"verdict":"unsure","reason":"It has no website to check.","sources":[]}`),
			Notify: []notify.Option{notify.WithRunner(func(string, ...string) error { return nil })}})
	if err != nil {
		t.Fatalf("building the agent: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	svc := a.Services()
	lead, _, err := svc.Leads.Upsert(t.Context(), leads.NewLead{Kind: "business", Name: "Harbor Dental",
		Country: "US", City: "Springfield", Segment: "A", Source: "test", SourceRef: "1"})
	if err != nil {
		t.Fatalf("adding a lead: %v", err)
	}

	if err := svc.Verify.HandleVerify(t.Context(), json.RawMessage(fmt.Sprintf(`{"lead_id":%d}`, lead.ID))); err != nil {
		t.Fatalf("lead.verify: %v", err)
	}
	if v, ok, err := svc.Verify.Latest(t.Context(), lead.ID); err != nil || !ok || v.Verdict != verify.Unsure {
		t.Errorf("the lead's verdict = %+v, %v, %v; want unsure", v, ok, err)
	}
}

func TestWithAURLTheSearcherAsksThatService(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		io.WriteString(w, `{"results":[{"url":"https://clinic.example/","title":"Harbor Dental","content":"Springfield"}]}`)
	}))
	defer srv.Close()

	results, err := newSearcher(srv.URL).Search(t.Context(), "Harbor Dental Springfield")
	if err != nil || asked != 1 || len(results) != 1 {
		t.Errorf("Search = %+v, %v after %d requests; want one result from the service", results, err, asked)
	}
}
