package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestEnvironmentsShowEachBrowserWithItsAgentsAccountsAndReading(t *testing.T) {
	f := newEnvFixture(t)
	studio, spare := f.environment("Studio browser"), f.environment("Spare browser")
	a, b := f.create("Web clients, Austin"), f.create("Accounting firm leads")
	f.use(a.ID, studio)
	f.use(b.ID, studio)
	f.addLinkedIn(studio)
	err := f.reg.AddSamples(t.Context(), []fleet.Sample{
		{At: t0.Add(-13 * time.Hour), Container: "browser-1", MemBytes: 100 << 20, RxBytes: 1 << 20, TxBytes: 1 << 20},
		{At: t0.Add(-2 * time.Hour), Container: "browser-1", MemBytes: 300 << 20, RxBytes: 5 << 20, TxBytes: 2 << 20},
		{At: t0.Add(-time.Minute), Container: "browser-1", CPUMilli: 9, MemBytes: 310 << 20, RxBytes: 29 << 20, TxBytes: 9 << 20},
	})
	if err != nil {
		t.Fatal(err)
	}

	var got environmentsJSON
	f.getJSON("/api/environments", &got)
	if got.Max != 5 || len(got.Environments) != 2 || got.Environments[1].Slot != spare {
		t.Fatalf("GET /api/environments = %+v, want both environments in slot order of 5", got)
	}
	e := got.Environments[0]
	if e.Name != "Studio browser" || !e.Running || e.Sample == nil || e.Sample.MemBytes != 310<<20 || e.Sample.CPUMilli != 9 {
		t.Errorf("Studio browser = %+v, want running with the latest reading", e)
	}
	// Today's traffic counts from the first reading since midnight.
	if e.RxBytes != 24<<20 || e.TxBytes != 7<<20 {
		t.Errorf("today's traffic = %d in, %d out; want 24 MB in, 7 MB out", e.RxBytes, e.TxBytes)
	}
	if len(e.Agents) != 2 || e.Agents[0].Name != "Web clients, Austin" || e.Agents[1].ID != b.ID {
		t.Errorf("agents = %+v, want both agents by name", e.Agents)
	}
	if len(e.Accounts) != 1 || e.Accounts[0].Label != "LinkedIn" || e.Accounts[0].State != "signed_out" ||
		e.Accounts[0].TermsAcceptedAt == nil || e.Accounts[0].ReadLimits.Inbox != 48 || e.Accounts[0].FullCaps.Message != 15 {
		t.Errorf("accounts = %+v, want LinkedIn signed out with its terms time and limits", e.Accounts)
	}
	if e.Turn != nil {
		t.Errorf("turn = %+v, want free", e.Turn)
	}
	if s := got.Environments[1]; len(s.Agents) != 0 || len(s.Accounts) != 0 || s.Sample != nil {
		t.Errorf("Spare browser = %+v, want no agents, no accounts and no reading", s)
	}
	if len(got.Agents) != 2 || got.Agents[0].EnvSlot != studio || got.Agents[1].EnvSlot != studio {
		t.Errorf("agents' links = %+v, want both on the Studio browser", got.Agents)
	}
}

func TestEnvironmentCountsTodaysBrowserActionsPerAgent(t *testing.T) {
	f := newEnvFixture(t)
	slot := f.environment("Studio browser")
	a := f.create("Web clients, Austin")
	f.use(a.ID, slot)
	f.addLinkedIn(slot)
	lead := f.lead(a.ID, "Example Studio")
	for _, action := range []string{"comment", "comment", "message"} {
		msg := f.message(a.ID, lead, "out", "sent", "", 1, t0.Add(-time.Hour))
		f.exec(a.ID, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at,
			external_id, fail_reason) VALUES (?, 'linkedin', ?, 'linkedin:x', ?, ?, '', '')`,
			msg, action, store.Ms(t0.Add(-time.Hour)), store.Ms(t0.Add(-time.Hour)))
	}
	got := f.env(slot).Environment.Agents
	if len(got) != 1 || got[0].Comments != 2 || got[0].Messages != 1 || got[0].Connects != 0 {
		t.Errorf("agents = %+v, want 2 comments and 1 message today", got)
	}
}

func TestCreateEnvironmentNeedsANewNameAndAFreePlace(t *testing.T) {
	f := newEnvFixture(t)
	for _, name := range []string{"One", "Two", "Three", "Four"} {
		f.environment(name)
	}
	for _, tc := range []struct {
		body, field string
		status      int
	}{
		{`{"name":"  "}`, "name", http.StatusUnprocessableEntity},
		{`{"name":"One"}`, "name", http.StatusUnprocessableEntity},
		{`{"name":"Six"}`, "", http.StatusConflict},
	} {
		if tc.status == http.StatusConflict {
			f.environment("Five")
		}
		rec := f.do(http.MethodPost, "/api/environments", tc.body)
		var body errorBody
		apitest.JSON(t, rec, &body)
		if rec.Code != tc.status || (tc.field != "" && body.Error.Fields[tc.field] == "") {
			t.Errorf("POST %s = %d %+v, want %d naming %q", tc.body, rec.Code, body.Error, tc.status, tc.field)
		}
	}
	if envs, _ := f.reg.Environments(t.Context()); len(envs) != 5 {
		t.Errorf("there are %d environments, want 5", len(envs))
	}
}

func TestArchiveIsRefusedWhileAnAgentUsesTheEnvironment(t *testing.T) {
	f := newEnvFixture(t)
	slot := f.environment("Studio browser")
	a := f.create("Web clients, Austin")
	f.use(a.ID, slot)
	path := fmt.Sprintf("/api/environments/%d/archive", slot)

	rec := f.do(http.MethodPost, path, "")
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusConflict || body.Error.Code != "in_use" {
		t.Errorf("archiving a used environment = %d %+v, want 409 in_use", rec.Code, body.Error)
	}
	f.use(a.ID, 0)
	if rec := f.do(http.MethodPost, path, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("archiving an unused environment = %d %s, want 204", rec.Code, rec.Body)
	}
	if rec := f.do(http.MethodGet, fmt.Sprintf("/api/environments/%d", slot), ""); rec.Code != http.StatusNotFound {
		t.Errorf("GET an archived environment = %d, want 404", rec.Code)
	}
}

func TestAddAccountNeedsTheTermsAcceptedAndAKnownNetwork(t *testing.T) {
	f := newEnvFixture(t)
	slot := f.environment("Studio browser")
	path := fmt.Sprintf("/api/environments/%d/accounts", slot)
	if got := f.env(slot).AddNetworks; len(got) != 1 || got[0].Name != "linkedin" || got[0].Label != "LinkedIn" {
		t.Errorf("networks to add = %+v, want LinkedIn", got)
	}
	for body, field := range map[string]string{
		`{"network":"linkedin","accept_terms":false}`: "accept_terms",
		`{"network":"myspace","accept_terms":true}`:   "network",
	} {
		rec := f.do(http.MethodPost, path, body)
		var got errorBody
		apitest.JSON(t, rec, &got)
		if rec.Code != http.StatusUnprocessableEntity || got.Error.Fields[field] == "" {
			t.Errorf("POST %s = %d %+v, want 422 naming %s", body, rec.Code, got.Error, field)
		}
	}
	if got := f.env(slot).Environment.Accounts; len(got) != 0 {
		t.Fatalf("a refused account was added: %+v", got)
	}
	f.addLinkedIn(slot)
	d := f.env(slot)
	if len(d.Environment.Accounts) != 1 || d.Environment.Accounts[0].State != "signed_out" || len(d.AddNetworks) != 0 {
		t.Errorf("after adding LinkedIn = %+v, want it signed out and nothing left to add", d)
	}
	if rec := f.do(http.MethodPost, "/api/environments/4/accounts", `{"network":"linkedin","accept_terms":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("adding to an empty slot = %d, want 404", rec.Code)
	}
}

func TestSignInCheckThenGoLiveFollowTheOneOrder(t *testing.T) {
	f := newEnvFixture(t)
	slot := f.environment("Studio browser")
	f.addLinkedIn(slot)
	base := fmt.Sprintf("/api/environments/%d/accounts/linkedin", slot)

	rec := f.do(http.MethodPost, base+"/live", "")
	var refused errorBody
	apitest.JSON(t, rec, &refused)
	if rec.Code != http.StatusConflict || refused.Error.Code != "not_reading_only" {
		t.Errorf("going live while signed out = %d %+v, want 409 not_reading_only", rec.Code, refused.Error)
	}
	for _, signedIn := range []bool{false, true} {
		f.network.set(signedIn)
		rec := f.do(http.MethodPost, base+"/check", "")
		var got struct {
			SignedIn bool `json:"signed_in"`
		}
		apitest.JSON(t, rec, &got)
		if rec.Code != http.StatusOK || got.SignedIn != signedIn {
			t.Errorf("check with signed in %v = %d %+v", signedIn, rec.Code, got)
		}
	}
	if s := f.env(slot).Environment.Accounts[0]; s.State != "read_only" || s.SignedInAt != nil && s.SignedInAt.IsZero() {
		t.Errorf("after a passing check = %+v, want reading only", s)
	}
	if rec := f.do(http.MethodPost, base+"/live", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("going live from reading only = %d %s, want 204", rec.Code, rec.Body)
	}
	acc := f.env(slot).Environment.Accounts[0]
	if acc.State != "live" || acc.RampDay != 1 || acc.RampDays != 14 || acc.Caps.Comment != 2 {
		t.Errorf("after going live = %+v, want live on ramp day 1 of 14 at 2 comments", acc)
	}
	if rec := f.do(http.MethodPost, fmt.Sprintf("/api/environments/%d/accounts/bluesky/check", slot), ""); rec.Code != http.StatusNotFound {
		t.Errorf("checking a network the environment lacks = %d, want 404", rec.Code)
	}
}

func TestStoppedAccountSaysWhyAndWhen(t *testing.T) {
	f := newEnvFixture(t)
	slot := f.environment("Founder browser")
	f.addLinkedIn(slot)
	for _, state := range []string{"read_only", "stopped"} {
		if err := f.reg.SetAccountState(t.Context(), slot, "linkedin", state, "verification"); err != nil {
			t.Fatal(err)
		}
	}
	acc := f.env(slot).Environment.Accounts[0]
	if acc.State != "stopped" || acc.StopReason != "verification" || acc.StoppedAt == nil {
		t.Errorf("stopped account = %+v, want stopped for verification, with its time", acc)
	}
}

func TestUnknownEnvironmentSlotIs404(t *testing.T) {
	f := newEnvFixture(t)
	for _, path := range []string{"/api/environments/0", "/api/environments/6", "/api/environments/x", "/api/environments/2"} {
		rec := f.do(http.MethodGet, path, "")
		var body errorBody
		apitest.JSON(t, rec, &body)
		if rec.Code != http.StatusNotFound || body.Error.Code != "no_such_environment" {
			t.Errorf("GET %s = %d %+v, want 404 no_such_environment", path, rec.Code, body.Error)
		}
	}
}

func TestAgentEnvironmentLinkAsToday(t *testing.T) {
	f := newEnvFixture(t)
	studio, founder := f.environment("Studio browser"), f.environment("Founder browser")
	a := f.create("Web clients, Austin")
	path := "/api/agents/" + a.ID + "/environment"

	for _, slot := range []int{studio, founder, 0} {
		rec := f.do(http.MethodPut, path, fmt.Sprintf(`{"slot":%d}`, slot))
		var got envUserJSON
		apitest.JSON(t, rec, &got)
		if rec.Code != http.StatusOK || got.ID != a.ID || got.EnvSlot != slot {
			t.Errorf("PUT slot %d = %d %+v, want 200 and the new link", slot, rec.Code, got)
		}
		env, ok, err := f.reg.EnvironmentOf(t.Context(), a.ID)
		if err != nil || ok != (slot != 0) || (ok && env != slot) {
			t.Errorf("after PUT slot %d the registry says %d %v %v", slot, env, ok, err)
		}
	}
	for _, body := range []string{`{"slot":4}`, `{"slot":9}`, `{"slot":-1}`} {
		rec := f.do(http.MethodPut, path, body)
		var got errorBody
		apitest.JSON(t, rec, &got)
		if rec.Code != http.StatusUnprocessableEntity || got.Error.Fields["slot"] == "" {
			t.Errorf("PUT %s = %d %+v, want 422 naming slot", body, rec.Code, got.Error)
		}
	}
	if rec := f.do(http.MethodPut, "/api/agents/ag_7k2m9x4qpz3c/environment", `{"slot":1}`); rec.Code != http.StatusNotFound {
		t.Errorf("PUT for an unknown agent = %d, want 404", rec.Code)
	}
}

// The one agent route here changes data, so instead of apitest.CrossAgent's
// GET it proves that B's ID changes B's link and never A's.
func TestAgentEnvironmentLinkKeepsAgentsApart(t *testing.T) {
	f := newEnvFixture(t)
	studio, founder := f.environment("Studio browser"), f.environment("Founder browser")
	a, b := f.create("Web clients, Austin"), f.create("Accounting firm leads")
	f.use(a.ID, studio)
	f.use(b.ID, founder)
	f.use(b.ID, 0)
	if env, ok, _ := f.reg.EnvironmentOf(t.Context(), a.ID); !ok || env != studio {
		t.Errorf("agent A's environment = %d %v after B's changes, want %d", env, ok, studio)
	}
	if _, ok, _ := f.reg.EnvironmentOf(t.Context(), b.ID); ok {
		t.Error("agent B still uses an environment after choosing none")
	}
}
