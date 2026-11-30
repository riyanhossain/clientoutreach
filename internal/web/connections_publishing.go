package web

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// postizKey is the secret holding this bot's Postiz workspace key.
const postizKey secrets.Name = "postiz_key"

// publishingInput is what the Publishing panel's last POST asked for and what
// its test found. It never holds the key.
type publishingInput struct {
	perWeek  string
	networks []string // chosen, in settings.SocialNetworks order
	tested   bool
	accounts []postiz.Account // what the test found
	result   *testResult
}

// publishingPanel is the Publishing panel of the Connections screen. It never
// holds the key.
type publishingPanel struct {
	On           bool   // OUTREACH_POSTIZ_API is set
	FleetURL     string // the fleet's Publishing screen, in a fleet
	KeyState     string // "Set on 3 Dec" or "Not set"
	PostsPerWeek string
	TestedAt     string // set after a test that reached the workspace
	Found        string
	Result       *testResult
	Networks     []networkRow
}

// networkRow is one network: what the test found for it, and whether this bot
// posts to it.
type networkRow struct {
	Network, Name   string // "linkedin", "LinkedIn"
	Pill, PillClass string // "" before a test
	Note            string
	Chosen          bool
	Unavailable     bool // the test found no account for it, or more than one
}

func (s *Server) savePublishing(w http.ResponseWriter, r *http.Request) {
	s.postPublishing(w, r, false)
}

func (s *Server) testPublishing(w http.ResponseWriter, r *http.Request) {
	s.postPublishing(w, r, true)
}

// postPublishing tests the workspace and, unless testOnly, keeps a typed key,
// the networks and posts per week once each chosen network has exactly one
// account there. A save with no new key and no network needs no test.
func (s *Server) postPublishing(w http.ResponseWriter, r *http.Request, testOnly bool) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	in := &publishingInput{perWeek: strings.TrimSpace(r.PostForm.Get("posts_per_week"))}
	for _, n := range settings.SocialNetworks() {
		if slices.Contains(r.PostForm["network"], n) {
			in.networks = append(in.networks, n)
		}
	}
	key := strings.TrimSpace(r.PostForm.Get("key"))
	perWeek, err := strconv.Atoi(in.perWeek)
	switch {
	case !testOnly && (err != nil || perWeek < 0 || perWeek > 14):
		in.result = failed("Posts per week is a whole number from 0 to 14.")
	case testOnly || key != "" || len(in.networks) > 0:
		in.result = s.testWorkspace(r.Context(), key, in)
	}
	if in.result == nil && !testOnly {
		in.result = refusedNetworks(in)
	}
	if testOnly || in.result != nil {
		s.renderConnections(w, r, connectionsInput{publishing: in})
		return
	}
	s.keep(w, r, s.storePublishing(r.Context(), key, in.networks, perWeek))
}

// testWorkspace lists the accounts in this bot's workspace into in, with the
// typed key or else the kept one, always at OUTREACH_POSTIZ_API. It returns
// why the test could not run, or nil.
func (s *Server) testWorkspace(ctx context.Context, key string, in *publishingInput) *testResult {
	var err error
	switch {
	case key != "":
		in.accounts, err = postiz.Accounts(ctx, s.d.PostizAPI, key, http.DefaultClient)
	case s.d.Secrets.Has(postizKey):
		in.accounts, err = postiz.KeptAccounts(ctx, s.d.PostizAPI, s.d.Secrets, http.DefaultClient)
	default:
		return failed("Paste this bot's workspace key from the publisher first.")
	}
	if err != nil {
		// postiz errors never carry the key or Postiz's answer.
		slog.WarnContext(ctx, "publisher test failed", "err", err)
		return failed("The publisher did not accept the key, or did not answer. Check the key, and that publishing is on in the fleet.")
	}
	in.tested = true
	return nil
}

// refusedNetworks says why the chosen networks cannot be kept, or nil.
func refusedNetworks(in *publishingInput) *testResult {
	var names []string
	for _, n := range in.networks {
		if len(accountsOn(in.accounts, n)) != 1 {
			names = append(names, networkName(n))
		}
	}
	if len(names) == 0 {
		return nil
	}
	return failed("Not saved: " + andList(names) + " cannot be chosen. A network needs exactly one account in this bot's workspace; see why below.")
}

// storePublishing keeps a typed key, the networks and posts per week.
func (s *Server) storePublishing(ctx context.Context, key string, networks []string, perWeek int) error {
	if key != "" {
		if err := s.d.Secrets.Set(postizKey, key); err != nil {
			return fmt.Errorf("keeping the publisher key: %w", err)
		}
	}
	if err := s.d.Settings.SetPublishNetworks(ctx, networks); err != nil {
		return err
	}
	return s.d.Settings.SetPostsPerWeek(ctx, perWeek)
}

// fillPublishing fills the Publishing panel from the saved choices, or from
// in when the panel was just posted.
func (s *Server) fillPublishing(ctx context.Context, v *connectionsView, now time.Time, in *publishingInput) error {
	p := &v.Publishing
	if s.d.FleetPublicURL != "" {
		p.FleetURL = strings.TrimSuffix(s.d.FleetPublicURL, "/") + "/publishing"
	}
	if p.On = s.d.PostizAPI != ""; !p.On {
		return nil
	}
	p.KeyState = "Not set"
	if at := s.d.Secrets.SetAt(postizKey); !at.IsZero() {
		p.KeyState = "Set on " + at.In(now.Location()).Format("2 Jan")
	}
	if in == nil {
		n, err := s.d.Settings.PostsPerWeek(ctx)
		if err != nil {
			return err
		}
		ns, err := s.d.Settings.PublishNetworks(ctx)
		if err != nil {
			return err
		}
		in = &publishingInput{perWeek: strconv.Itoa(n), networks: ns}
	}
	p.PostsPerWeek, p.Result = in.perWeek, in.result
	if in.tested {
		p.TestedAt, p.Found = when(now, now), found(in.accounts)
	}
	for _, n := range settings.SocialNetworks() {
		capPerDay, err := s.d.Settings.CapFor(ctx, n, "post")
		if err != nil {
			return err
		}
		p.Networks = append(p.Networks, newNetworkRow(n, in, capPerDay))
	}
	return nil
}

// newNetworkRow says what the test found for network and whether it can be
// chosen: only with exactly one account in the workspace.
func newNetworkRow(network string, in *publishingInput, capPerDay int) networkRow {
	name, limit := networkName(network), posts.Limit(network)
	row := networkRow{Network: network, Name: name, Chosen: slices.Contains(in.networks, network),
		Note: fmt.Sprintf("Up to %d characters, cap %d a day.", limit, capPerDay)}
	if !in.tested {
		return row
	}
	accounts := accountsOn(in.accounts, network)
	switch len(accounts) {
	case 0:
		row.Pill, row.PillClass, row.Unavailable = "No account", "neg", true
		row.Note = "No " + name + " account is connected in this bot's workspace. Cannot be chosen: connect one in the publisher, then press Test."
	case 1:
		row.Pill, row.PillClass = "1 account", "pos"
		row.Note = fmt.Sprintf("Account found: %s · up to %d characters, cap %d a day.", accounts[0].Name, limit, capPerDay)
		if accounts[0].Disabled {
			row.Pill, row.PillClass = "Sign in again", "warn"
			row.Note += " Sign in again in the publisher before resuming on Channels."
		}
	default:
		names := make([]string, len(accounts))
		for i, a := range accounts {
			names[i] = a.Name
		}
		row.Pill, row.PillClass, row.Unavailable = count(len(accounts), "account", "accounts"), "warn", true
		row.Note = "Found " + andList(names) + ". Cannot be chosen: keep only one " + name +
			" account in this bot's workspace so the bot knows which one to post from, then press Test."
	}
	row.Chosen = row.Chosen && !row.Unavailable
	return row
}

// found says how many accounts the test found on the networks a bot posts to.
func found(accounts []postiz.Account) string {
	total, networks := 0, 0
	for _, n := range settings.SocialNetworks() {
		if k := len(accountsOn(accounts, n)); k > 0 {
			total, networks = total+k, networks+1
		}
	}
	if total == 0 {
		return "Found no connected account for these networks in this bot's workspace."
	}
	return "Found " + count(total, "connected account", "connected accounts") + " across " +
		count(networks, "network", "networks") + " in this bot's workspace."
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

func networkName(network string) string {
	switch network {
	case "linkedin":
		return "LinkedIn"
	case "bluesky":
		return "Bluesky"
	case "mastodon":
		return "Mastodon"
	}
	return network
}

// andList joins words as "a", "a and b" or "a, b and c".
func andList(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, "")
}
