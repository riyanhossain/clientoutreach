package e2e

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// agentList is GET /api/agents's answer.
type agentList struct {
	Agents []struct {
		ID    string `json:"id"`
		State string `json:"state"`
	} `json:"agents"`
}

func agentName(n int) string { return fmt.Sprintf("Example agent %d", n) }

// The R8 exit check (architecture-web §16): the owner runs seven agents
// from the web app, signed in, through the JSON API only, and each agent is
// kept apart.
func TestOwnerRunsSevenAgentsFromTheWebApp(t *testing.T) {
	t.Parallel()
	practice := dentist(701, "agentfour.example.net")
	w := newWebApp(t, practice)
	o := w.owner
	var approvalID int64

	w.step("the setup code creates the owner once", func(t *testing.T) {
		setup := map[string]string{"code": w.code, "email": ownerEmail, "password": ownerPassword}
		o.mustSignIn("/api/auth/setup", setup, http.StatusCreated)
		o.cookie = nil
		setup["email"] = "someone@example.com"
		rec := o.send(http.MethodPost, "/api/auth/setup", setup)
		if rec.Code != http.StatusConflict {
			t.Errorf("a second use of the setup code answered %d, want 409:\n%s", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), w.code) {
			t.Error("the refusal carries the setup code")
		}
	})

	w.step("the owner signs in and runs seven agents", func(t *testing.T) {
		o.mustSignIn("/api/auth/sign-in", map[string]string{"email": ownerEmail, "password": ownerPassword},
			http.StatusNoContent)
		for n := 1; n <= 7; n++ {
			var a struct {
				ID string `json:"id"`
			}
			o.expect(http.MethodPost, "/api/agents", map[string]string{"name": agentName(n), "goal": "book_calls"},
				&a, http.StatusCreated)
			if !strings.HasPrefix(a.ID, "ag_") || slices.Contains(w.ids, a.ID) {
				t.Fatalf("agent %d got the ID %q; the others have %v", n, a.ID, w.ids)
			}
			w.ids = append(w.ids, a.ID)
		}
		var list agentList
		o.expect(http.MethodGet, "/api/agents", nil, &list, http.StatusOK)
		if len(list.Agents) != 7 {
			t.Fatalf("the owner sees %d agents, want 7", len(list.Agents))
		}
		for _, a := range list.Agents {
			if a.State != "running" {
				t.Errorf("agent %s is %s, want running", a.ID, a.State)
			}
			// The agent's own routes answer only while the host runs it.
			o.expect(http.MethodGet, "/api/agents/"+a.ID+"/overview", nil, nil, http.StatusOK)
		}
	})

	w.step("agent four's approval sends through the guard", func(t *testing.T) {
		w.use(w.ids[3])
		w.findAndDraft(5)
		var page struct {
			Groups []struct {
				Items []struct {
					ID int64 `json:"id"`
				} `json:"items"`
			} `json:"groups"`
		}
		w.getOK("/approvals", &page)
		if len(page.Groups) != 1 || len(page.Groups[0].Items) != 1 {
			t.Fatalf("agent four's approvals = %+v, want one item", page)
		}
		approvalID = page.Groups[0].Items[0].ID
		w.postOK(fmt.Sprintf("/approvals/%d/approve", approvalID), nil)

		raw := w.runUntilSent(1)[0]
		if !slices.Equal(raw.To, []string{practice.address()}) {
			t.Errorf("the email went to %v, want %s", raw.To, practice.address())
		}
		// The guard writes a ledger row before the send and confirms it after.
		id := strings.Trim(parseMail(t, raw).Header.Get("Message-ID"), "<>")
		var confirmed bool
		err := w.db().QueryRowContext(w.ctx, `SELECT confirmed_at IS NOT NULL FROM send_ledger
			WHERE external_id = ? AND to_addr = ?`, id, practice.address()).Scan(&confirmed)
		if err != nil || !confirmed {
			t.Errorf("the email's send_ledger row: confirmed %v, %v", confirmed, err)
		}
	})

	w.step("agent two's ID never returns agent four's data", func(t *testing.T) {
		lead := w.leadAt(practice.host)
		for path, marker := range map[string]string{
			"/api/agents/{id}/leads":                                 practice.name,
			fmt.Sprintf("/api/agents/{id}/leads/%d", lead.ID):        practice.name,
			fmt.Sprintf("/api/agents/{id}/approvals/%d", approvalID): practice.name,
			"/api/agents/{id}/campaigns":                             "Springfield dentists",
		} {
			apitest.CrossAgent(t, o.signedIn(), path, w.ids[3], w.ids[1], marker)
		}
	})

	w.step("deleting agent six keeps its do-not-contact entries", func(t *testing.T) {
		six, ok := w.host.Agent(w.ids[5])
		dir := filepath.Join(w.dir, "agents", w.ids[5])
		if _, err := os.Stat(dir); !ok || err != nil {
			t.Fatalf("agent six before the delete: running %v, data dir %v", ok, err)
		}
		// As the inbox records an opt-out.
		gone := "gone@optout.example.org"
		w.check(six.Guard().Suppress(w.ctx, safety.Suppression{Kind: "email", Value: gone, Reason: "stop"}),
			"suppressing for agent six")

		o.expect(http.MethodDelete, "/api/agents/"+w.ids[5], map[string]string{"confirm_name": agentName(6)},
			nil, http.StatusNoContent)
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("agent six's data dir after the delete: %v, want it gone", err)
		}
		o.expect(http.MethodGet, "/api/agents/"+w.ids[5]+"/overview", nil, nil, http.StatusNotFound)
		res, err := w.reg.Check(w.ctx, fleetclient.CheckRequest{AgentID: w.ids[0], To: gone})
		if err != nil || res.Allowed || res.Reason != "suppressed" {
			t.Errorf("the shared list's answer for agent six's opt-out = %+v, %v; want suppressed", res, err)
		}
	})

	w.step("no session gets 401 and another origin gets 403", func(t *testing.T) {
		cookie := o.cookie
		o.cookie = nil
		o.expect(http.MethodGet, "/api/agents", nil, nil, http.StatusUnauthorized)
		o.cookie = cookie

		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/api/agents",
			strings.NewReader(`{"name":"Elsewhere","goal":"book_calls"}`))
		req.Header.Set("Origin", "https://elsewhere.example.com")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		o.signedIn().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("a change from another origin answered %d, want 403:\n%s", rec.Code, rec.Body)
		}
		var list agentList
		o.expect(http.MethodGet, "/api/agents", nil, &list, http.StatusOK)
		if len(list.Agents) != 6 {
			t.Errorf("the owner sees %d agents, want the 6 left after the delete", len(list.Agents))
		}
	})
}
