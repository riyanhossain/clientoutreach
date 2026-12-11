package api

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestFirstRunNeverReturnsASecret(t *testing.T) {
	f := newWelcomeFixture(t)
	m := f.mail.AddMailbox("studio@example.com", "studio@example.com", knownPassword)
	var bodies []string
	keep := func(method, path string, body any) string {
		rec := f.send(method, path, body)
		bodies = append(bodies, rec.Body.String())
		return rec.Body.String()
	}

	// The walkthrough as the screens send it: the job, the model, the mailbox.
	for _, step := range []string{"0", "1", "2"} {
		keep(http.MethodGet, "/api/welcome/"+step, nil)
	}
	keep(http.MethodGet, "/api/starts", nil)
	id := f.createJob(job("Web clients, Austin"))
	agent := "/api/agents/" + id
	keep(http.MethodPatch, agent+"/settings", map[string]any{"llm_daily_budget_micros": 1_000_000,
		"llm_models": map[string]string{"score": "example/small", "draft": "example/large"}})
	keep(http.MethodPost, agent+"/connections/model/test", modelBody(f.provider, knownKey))
	if got := keep(http.MethodPost, agent+"/connections/model", modelBody(f.provider, knownKey)); !strings.Contains(got, `"ok":true`) {
		t.Fatalf("connecting the model: %s", got)
	}
	test := mailboxBody(m, knownPassword)
	test["test_only"] = true
	keep(http.MethodPost, agent+"/connections/mailboxes", test)
	if got := keep(http.MethodPost, agent+"/connections/mailboxes", mailboxBody(m, knownPassword)); !strings.Contains(got, `"ok":true`) {
		t.Fatalf("connecting the mailbox: %s", got)
	}
	for _, step := range []string{"0", "1", "2", "3", "4", "5"} {
		keep(http.MethodGet, "/api/welcome/"+step+"?agent="+id, nil)
	}
	for _, path := range []string{agent + "/connections", agent + "/settings", agent + "/brief", "/api/agents"} {
		keep(http.MethodGet, path, nil)
	}

	if v := f.welcome("/api/welcome/0?agent=" + id); v.Step != 5 || !v.Agent.HasModel || !v.Agent.HasSender {
		t.Fatalf("after the walkthrough the agent is %+v on step %d, want connected on step 5", v.Agent, v.Step)
	}
	for _, body := range bodies {
		for _, secret := range []string{knownKey, knownPassword} {
			if strings.Contains(body, secret) {
				t.Errorf("a response carries a secret typed during the walkthrough:\n%s", body)
			}
		}
	}
}

func TestJobIsCheckedBeforeAnythingIsSaved(t *testing.T) {
	f := newWelcomeFixture(t)
	bad := job("")
	bad["answers"], bad["identity_name"], bad["budget"], bad["countries"] = []string{" "}, "", "lots", []string{"US", "XX"}
	bad["goal"] = "sell_anything"

	rec := f.send(http.MethodPost, "/api/welcome/2", bad)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a bad job answered %d %s, want 422", rec.Code, rec.Body)
	}
	var got struct{ Error apiError }
	apitest.JSON(t, rec, &got)
	for _, field := range []string{"name", "goal", "answers", "identity", "budget", "countries"} {
		if got.Error.Fields[field] == "" {
			t.Errorf("no message for %q in %v", field, got.Error.Fields)
		}
	}
	if agents, _ := f.reg.ListAgents(t.Context()); len(agents) != 0 {
		t.Errorf("a refused job created %d agents", len(agents))
	}
}

// failingConfigure creates agents whose settings can no longer be written.
type failingConfigure struct{ *host.Host }

func (h failingConfigure) Create(ctx context.Context, name, goal string) (fleet.Agent, error) {
	a, err := h.Host.Create(ctx, name, goal)
	if err != nil {
		return a, err
	}
	inst, _ := h.Agent(a.ID)
	_, err = inst.Services().DB.ExecContext(ctx, `CREATE TRIGGER forced_failure BEFORE INSERT ON settings
		BEGIN SELECT RAISE(ABORT, 'forced failure'); END`)
	return a, err
}

func TestFailedConfigureLeavesNoAgent(t *testing.T) {
	f := newWelcomeFixture(t)
	f.h = New(Deps{Agents: f.host, Host: failingConfigure{f.host}, Registry: f.reg, Gate: pass, Auth: fakeAuth{},
		UI: testUI, Clock: f.clk})

	rec := f.send(http.MethodPost, "/api/welcome/2", job("Web clients, Austin"))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("a failed configure answered %d %s, want 500", rec.Code, rec.Body)
	}
	if agents, _ := f.reg.ListAgents(t.Context()); len(agents) != 0 {
		t.Errorf("%d half-made agents are left in the registry", len(agents))
	}
	if dirs, _ := os.ReadDir(f.dir + "/agents"); len(dirs) != 0 {
		t.Errorf("%d agent data directories are left", len(dirs))
	}
}

func TestJobCountriesOnlyNarrow(t *testing.T) {
	f := newWelcomeFixture(t)
	j := job("Web clients, Austin")
	j["countries"] = []string{"US", "CA", "GB"} // on, published only, off in the seed

	id := f.createJob(j)

	countries, err := f.svc(id).Settings.Countries(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	seed := settings.TargetCountries()
	for _, c := range countries {
		i := slices.IndexFunc(seed, func(s settings.Country) bool { return s.Code == c.Code })
		want := settings.EmailMode("off")
		if slices.Contains(j["countries"].([]string), c.Code) {
			want = seed[i].EmailMode
		}
		if c.EmailMode != want {
			t.Errorf("%s is %q, want %q", c.Code, c.EmailMode, want)
		}
	}
}
