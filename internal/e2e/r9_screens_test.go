package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// The screens the R9 exit check drives, through the JSON API as the web app
// calls it.

// lead is a business the owner imports or types in, at host. Its rows and
// forms put it in segment B, which the map campaign (segment A) never takes.
func lead(name, host string) business { return business{name: name, host: host} }

// row is b as a line of a CSV file, with its website when site.
func (b business) row(site bool) string {
	website := ""
	if site {
		website = "http://" + b.host + "/"
	}
	return strings.Join([]string{b.name, website, b.address(), "US", "Springfield", "B"}, ",")
}

// pending lists the Approvals screen's items of kind ("sequence", "reply")
// by the name shown, which is the lead's.
func (r *r9) pending(kind string) map[string]int64 {
	r.t.Helper()
	var page struct {
		Groups []struct {
			Kind  string `json:"kind"`
			Items []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"items"`
		} `json:"groups"`
	}
	r.getOK("/approvals", &page)
	out := map[string]int64{}
	for _, g := range page.Groups {
		if g.Kind == kind {
			for _, it := range g.Items {
				out[it.Name] = it.ID
			}
		}
	}
	return out
}

// approve presses Approve on the waiting item of kind for b.
func (r *r9) approve(kind string, b business) {
	r.t.Helper()
	id, ok := r.pending(kind)[b.name]
	if !ok {
		r.t.Fatalf("no %s waits for %s among %v", kind, b.name, r.pending(kind))
	}
	r.postOK("/approvals/"+strconv.FormatInt(id, 10)+"/approve", nil)
}

// leadView is what the lead page's API answers about a lead.
type leadView struct {
	Lead struct {
		ID    int64  `json:"id"`
		Stage string `json:"stage"`
	} `json:"lead"`
	Verification *struct {
		Verdict string          `json:"verdict"`
		Reason  string          `json:"reason"`
		Sources []verify.Result `json:"sources"`
	} `json:"verification"`
	Contact struct {
		Contactable bool   `json:"contactable"`
		Reason      string `json:"reason"`
	} `json:"contact"`
}

// leadOf finds b on the Leads screen and reads its lead page.
func (r *r9) leadOf(b business) leadView {
	r.t.Helper()
	type row struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	var list struct {
		Leads []row `json:"leads"`
	}
	r.getOK("/leads?q="+url.QueryEscape(b.name), &list)
	i := slices.IndexFunc(list.Leads, func(l row) bool { return l.Name == b.name })
	if i < 0 {
		r.t.Fatalf("no lead named %s on the Leads screen", b.name)
	}
	var v leadView
	r.getOK("/leads/"+strconv.FormatInt(list.Leads[i].ID, 10), &v)
	return v
}

// addLead types b in on the Leads screen, with its website when site.
func (r *r9) addLead(b business, site bool) {
	r.t.Helper()
	in := map[string]string{"name": b.name, "email": b.address(), "country": "US", "city": "Springfield",
		"segment": "B"}
	if site {
		in["website"] = "http://" + b.host + "/"
	}
	r.postOK("/leads", in)
}

// importAnswer is the Leads screen's answer to a CSV import.
type importAnswer struct {
	Created int `json:"created"`
	Errors  []struct {
		Line    int    `json:"line"`
		Message string `json:"message"`
	} `json:"errors"`
}

// importCSV imports file on the Leads screen, failing unless it is taken.
func (r *r9) importCSV(file string) importAnswer {
	r.t.Helper()
	req := httptest.NewRequestWithContext(r.ctx, http.MethodPost, origin+"/api/agents/"+r.id+"/leads/import",
		strings.NewReader("name,website,email,country,city,segment\n"+file))
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "text/csv")
	req.AddCookie(r.owner.cookie)
	rec := httptest.NewRecorder()
	r.owner.handler.ServeHTTP(rec, req)
	var a importAnswer
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &a) != nil {
		r.t.Fatalf("importing the CSV file answered %d:\n%s", rec.Code, rec.Body)
	}
	return a
}

// createCampaign saves an active campaign on the Campaigns screen and
// returns its ID.
func (r *r9) createCampaign(in map[string]any) int64 {
	r.t.Helper()
	var c struct {
		ID int64 `json:"id"`
	}
	r.do(http.MethodPost, "/campaigns", in, &c)
	return c.ID
}

// importedCampaign takes the owner's imported and typed-in leads: segment B,
// no source of its own. Its minimum score is 0 because a lead with no site is
// never scored, so after the owner's "It's real" only a campaign that takes
// unscored leads drafts it.
func importedCampaign() map[string]any {
	return map[string]any{"name": "Imported leads", "segment": "B", "source": "manual", "status": "active",
		"daily_cap": 25, "min_score": 0, "countries": []string{"US"}}
}

// blocked lists the reasons the agent's guard held a send for, oldest first.
func (r *r9) blocked() []string {
	r.t.Helper()
	rows, err := r.db().QueryContext(r.ctx, `SELECT reason FROM actions WHERE type = 'send.blocked' ORDER BY id`)
	r.check(err, "listing held sends")
	defer rows.Close()
	var out []string
	for rows.Next() {
		var reason string
		r.check(rows.Scan(&reason), "reading a held send")
		out = append(out, reason)
	}
	r.check(rows.Err(), "listing held sends")
	return out
}
