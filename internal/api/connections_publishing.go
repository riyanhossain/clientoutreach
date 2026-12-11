package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// postizKey is the secret holding this agent's publisher workspace key.
const postizKey secrets.Name = "postiz_key"

// publishingPanel is the Publishing panel: off when this install publishes
// nothing. TestedAt and Found are set after a test reached the workspace.
type publishingPanel struct {
	On           bool         `json:"on"`
	Key          SecretState  `json:"key"`
	PostsPerWeek int          `json:"posts_per_week"`
	TestedAt     string       `json:"tested_at,omitempty"`
	Found        string       `json:"found,omitempty"`
	Networks     []networkRow `json:"networks"`
}

// networkRow is one network: what the test found for it, and whether this
// agent posts to it. Pill and Tone are empty before a test.
type networkRow struct {
	Network     string `json:"network"`
	Name        string `json:"name"`
	Pill        string `json:"pill,omitempty"`
	Tone        string `json:"tone,omitempty"`
	Note        string `json:"note"`
	Chosen      bool   `json:"chosen"`
	Unavailable bool   `json:"unavailable"` // the test found no account for it, or more than one
}

// publishingInput is the Publishing form. An empty Key keeps the kept key,
// which goes only to this install's publisher.
type publishingInput struct {
	Key          string   `json:"key"`
	PostsPerWeek int      `json:"posts_per_week"`
	Networks     []string `json:"networks"`
}

// publishingAnswer is a test's or a save's result with the panel as it
// stands after it.
type publishingAnswer struct {
	testResult
	Publishing publishingPanel `json:"publishing"`
}

// publishingState is what the panel shows: the networks and posts per week,
// as saved or as just posted, and what a test found.
type publishingState struct {
	perWeek  int
	networks []string // in settings.SocialNetworks order
	tested   bool
	accounts []postiz.Account
}

func savePublishing(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	postPublishing(w, r, svc, false)
}

func testPublishing(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	postPublishing(w, r, svc, true)
}

// postPublishing tests the workspace and, unless testOnly, keeps a typed key,
// the networks and posts per week once each chosen network has exactly one
// account there. A save with no new key and no network needs no test.
func postPublishing(w http.ResponseWriter, r *http.Request, svc app.Services, testOnly bool) {
	if svc.PostizAPI == "" {
		notFound(w, "no_publisher", "Social publishing is not set up on this install.")
		return
	}
	var in publishingInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	ctx, key := r.Context(), strings.TrimSpace(in.Key)
	st := publishingState{perWeek: in.PostsPerWeek}
	for _, n := range settings.SocialNetworks() {
		if slices.Contains(in.Networks, n) {
			st.networks = append(st.networks, n)
		}
	}
	res := testResult{OK: true}
	switch {
	case !testOnly && (in.PostsPerWeek < 0 || in.PostsPerWeek > 14):
		res = testFailed("Posts per week is a whole number from 0 to 14.")
	case testOnly || key != "" || len(st.networks) > 0:
		res = testWorkspace(ctx, svc, key, &st)
	}
	if res.OK && !testOnly {
		res = refusedNetworks(st)
	}
	var err error
	if res.OK && !testOnly {
		err = storePublishing(ctx, svc, key, st)
	}
	var a publishingAnswer
	if err == nil {
		a.Publishing, err = readPublishing(ctx, svc, st)
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	a.testResult = res
	writeJSON(w, http.StatusOK, a)
}

// testWorkspace lists the accounts in this agent's workspace into st, with
// the typed key or else the kept one, always at this install's publisher.
func testWorkspace(ctx context.Context, svc app.Services, key string, st *publishingState) testResult {
	var err error
	switch {
	case key != "":
		st.accounts, err = postiz.Accounts(ctx, svc.PostizAPI, key, http.DefaultClient)
	case svc.Secrets.Has(postizKey):
		st.accounts, err = postiz.KeptAccounts(ctx, svc.PostizAPI, svc.Secrets, http.DefaultClient)
	default:
		return testFailed("Paste this agent's workspace key from the publisher first.")
	}
	if err != nil {
		// postiz errors never carry the key or Postiz's answer.
		slog.WarnContext(ctx, "publisher test failed", "err", err)
		return testFailed("The publisher did not accept the key, or did not answer. " +
			"Check the key, and that publishing is on, on the Publishing screen.")
	}
	st.tested = true
	return testResult{OK: true}
}

// refusedNetworks says why the chosen networks cannot be kept.
func refusedNetworks(st publishingState) testResult {
	var names []string
	for _, n := range st.networks {
		if len(accountsOn(st.accounts, n)) != 1 {
			names = append(names, networkLabel(n))
		}
	}
	if len(names) == 0 {
		return testResult{OK: true}
	}
	return testFailed("Not saved: " + joinAnd(names) + " cannot be chosen. " +
		"A network needs exactly one account in this agent's workspace; see why below.")
}

// storePublishing keeps a typed key, the networks and posts per week.
func storePublishing(ctx context.Context, svc app.Services, key string, st publishingState) error {
	if key != "" {
		if err := storeSecret(ctx, svc, postizKey, string(postizKey), key); err != nil {
			return fmt.Errorf("keeping the publisher key: %w", err)
		}
	}
	if err := svc.Settings.SetPublishNetworks(ctx, st.networks); err != nil {
		return err
	}
	return svc.Settings.SetPostsPerWeek(ctx, st.perWeek)
}

// addPublishing fills the Publishing panel from the saved choices.
func addPublishing(ctx context.Context, svc app.Services, v *connectionsView, _ ownerClock) error {
	var st publishingState
	var err error
	if st.perWeek, err = svc.Settings.PostsPerWeek(ctx); err != nil {
		return err
	}
	if st.networks, err = svc.Settings.PublishNetworks(ctx); err != nil {
		return err
	}
	v.Publishing, err = readPublishing(ctx, svc, st)
	return err
}

func readPublishing(ctx context.Context, svc app.Services, st publishingState) (publishingPanel, error) {
	p := publishingPanel{On: svc.PostizAPI != "", Key: secretStateOf(svc.Secrets, postizKey),
		PostsPerWeek: st.perWeek, Networks: []networkRow{}}
	if !p.On {
		return p, nil
	}
	if st.tested {
		oc, err := ownerClockOf(ctx, svc)
		if err != nil {
			return publishingPanel{}, err
		}
		p.TestedAt, p.Found = oc.when(oc.now), foundText(st.accounts)
	}
	for _, n := range settings.SocialNetworks() {
		capPerDay, err := svc.Settings.CapFor(ctx, n, "post")
		if err != nil {
			return publishingPanel{}, err
		}
		p.Networks = append(p.Networks, readNetworkRow(n, st, capPerDay))
	}
	return p, nil
}

// readNetworkRow says what the test found for network and whether it can be
// chosen: only with exactly one account in the workspace.
func readNetworkRow(network string, st publishingState, capPerDay int) networkRow {
	name, limit := networkLabel(network), posts.Limit(network)
	row := networkRow{Network: network, Name: name, Chosen: slices.Contains(st.networks, network),
		Note: fmt.Sprintf("Up to %d characters, cap %d a day.", limit, capPerDay)}
	if !st.tested {
		return row
	}
	accounts := accountsOn(st.accounts, network)
	switch len(accounts) {
	case 0:
		row.Pill, row.Tone, row.Unavailable = "No account", "negative", true
		row.Note = "No " + name + " account is connected in this agent's workspace. Cannot be chosen: connect one in the publisher, then press Test."
	case 1:
		row.Pill, row.Tone = "1 account", "positive"
		row.Note = fmt.Sprintf("Account found: %s · up to %d characters, cap %d a day.", accounts[0].Name, limit, capPerDay)
		if accounts[0].Disabled {
			row.Pill, row.Tone = "Sign in again", "warning"
			row.Note += " Sign in again in the publisher before resuming on Channels."
		}
	default:
		names := make([]string, len(accounts))
		for i, a := range accounts {
			names[i] = a.Name
		}
		row.Pill, row.Tone, row.Unavailable = countOf(len(accounts), "account", "accounts"), "warning", true
		row.Note = "Found " + joinAnd(names) + ". Cannot be chosen: keep only one " + name +
			" account in this agent's workspace so the agent knows which one to post from, then press Test."
	}
	row.Chosen = row.Chosen && !row.Unavailable
	return row
}

// foundText says how many accounts the test found on the networks an agent
// posts to.
func foundText(accounts []postiz.Account) string {
	total, networks := 0, 0
	for _, n := range settings.SocialNetworks() {
		if k := len(accountsOn(accounts, n)); k > 0 {
			total, networks = total+k, networks+1
		}
	}
	if total == 0 {
		return "Found no connected account for these networks in this agent's workspace."
	}
	return "Found " + countOf(total, "connected account", "connected accounts") + " across " +
		countOf(networks, "network", "networks") + " in this agent's workspace."
}

func accountsOn(accounts []postiz.Account, network string) []postiz.Account {
	var on []postiz.Account
	for _, a := range accounts {
		if a.Network == network {
			on = append(on, a)
		}
	}
	return on
}
