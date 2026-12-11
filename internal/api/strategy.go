package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// strategyPage is the Strategy screen: the version being written or waiting
// for a decision, the approved one, and every version newest first.
type strategyPage struct {
	HasBrief  bool             `json:"has_brief"`
	WebSearch bool             `json:"web_search"`
	Lead      string           `json:"lead"`
	Rest      string           `json:"rest"`
	Candidate *strategyVersion `json:"candidate"` // writing, proposed, or the latest when it failed
	Approved  *strategyVersion `json:"approved"`
	History   []strategyRow    `json:"history"`
}

// strategyVersion is one version as a card. Section is its email section,
// nil while it is being written or when writing failed.
type strategyVersion struct {
	ID           int64             `json:"id"`
	Version      int               `json:"version"`
	Status       string            `json:"status"`
	StatusLabel  string            `json:"status_label"`
	Origin       string            `json:"origin"`
	Summary      string            `json:"summary"`
	DictatedText string            `json:"dictated_text"`
	FailReason   string            `json:"fail_reason"`
	Missing      []string          `json:"missing"`
	Section      *strategy.Section `json:"section"`
}

// strategyVersionPage is one version on its own and in the editor.
type strategyVersionPage struct {
	strategyVersion
	WebSearch       bool   `json:"web_search"`
	BasedOn         string `json:"based_on"`
	NextVersion     int    `json:"next_version"`     // the number an edit saves as
	ApprovedVersion int    `json:"approved_version"` // 0 when none is approved
}

// strategyStarted answers a request that stored a new version.
type strategyStarted struct {
	ID int64 `json:"id"`
}

// strategyReader reads one agent's versions as the screens show them, in the
// owner's timezone.
type strategyReader struct {
	clock     ownerClock
	all       []strategy.Version // newest first
	numbers   map[int64]int      // version number by id
	webSearch bool
}

func newStrategyReader(ctx context.Context, svc app.Services) (strategyReader, error) {
	clock, err := ownerClockOf(ctx, svc)
	if err != nil {
		return strategyReader{}, err
	}
	all, err := svc.Strategy.List(ctx)
	if err != nil {
		return strategyReader{}, err
	}
	webSearch, err := strategyWebSearch(ctx, svc)
	if err != nil {
		return strategyReader{}, err
	}
	numbers := map[int64]int{}
	for _, v := range all {
		numbers[v.ID] = v.Version
	}
	return strategyReader{clock: clock, all: all, numbers: numbers, webSearch: webSearch}, nil
}

func (s *server) getStrategy(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx := r.Context()
	brief, err := svc.Settings.BotBrief(ctx)
	if err != nil {
		internalError(w, r, err)
		return
	}
	sr, err := newStrategyReader(ctx, svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	p := strategyPage{HasBrief: strings.TrimSpace(brief) != "", WebSearch: sr.webSearch, History: []strategyRow{}}
	for i, v := range sr.all {
		switch {
		case v.Status == "approved":
			c := sr.card(v)
			p.Approved = &c
		case p.Candidate == nil && (v.Status == "writing" || v.Status == "proposed" || (v.Status == "failed" && i == 0)):
			c := sr.card(v)
			p.Candidate = &c
		}
		p.History = append(p.History, sr.row(v))
	}
	p.Lead, p.Rest = strategySubtitle(p)
	writeJSON(w, http.StatusOK, p)
}

func (s *server) getStrategyVersion(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := pathInt64(w, r, "sid")
	if !ok {
		return
	}
	sr, err := newStrategyReader(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	p := strategyVersionPage{WebSearch: sr.webSearch, NextVersion: 1}
	if len(sr.all) > 0 {
		p.NextVersion = sr.all[0].Version + 1
	}
	for _, v := range sr.all {
		if v.Status == "approved" {
			p.ApprovedVersion = v.Version
		}
		if v.ID == id {
			p.strategyVersion = sr.card(v)
			p.BasedOn = fmt.Sprintf("Version %d (%s %s)", v.Version, strings.ToLower(p.StatusLabel), sr.clock.when(v.CreatedAt))
		}
	}
	if p.ID == 0 {
		notFound(w, "no_such_version", "There is no such strategy version.")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) proposeStrategy(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	startStrategy(w, r, svc, svc.Strategy.Propose)
}

func (s *server) dictateStrategy(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var req struct{ Text string }
	if err := readJSON(r, &req); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		invalid(w, map[string]string{"text": "Write the strategy in your own words first."})
		return
	}
	startStrategy(w, r, svc, func(ctx context.Context) (int64, error) { return svc.Strategy.Dictate(ctx, text) })
}

// startStrategy stores a version for the planning model to write, which needs
// the brief, and answers with its id.
func startStrategy(w http.ResponseWriter, r *http.Request, svc app.Services, start func(context.Context) (int64, error)) {
	brief, err := svc.Settings.BotBrief(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	if strings.TrimSpace(brief) == "" {
		conflict(w, "no_brief", "Write the brief first: the agent plans its strategy from it.")
		return
	}
	id, err := start(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, strategyStarted{id})
}

func (s *server) approveStrategy(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	decideStrategy(w, r, svc.Strategy.Approve)
}

func (s *server) discardStrategy(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	decideStrategy(w, r, svc.Strategy.Discard)
}

func decideStrategy(w http.ResponseWriter, r *http.Request, decide func(context.Context, int64) error) {
	id, ok := pathInt64(w, r, "sid")
	if !ok {
		return
	}
	err := decide(r.Context(), id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		notFound(w, "no_such_version", "There is no such strategy version.")
	// The strategy package refuses any version but a proposed one in these words.
	case err != nil && strings.Contains(err.Error(), "only a proposed version"):
		conflict(w, "not_proposed", "Only a proposed version can be approved or discarded.")
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, struct{}{})
	}
}

// strategyWebSearch says whether the agent can search the web, by asking
// the strategy package whether a section with a search phrase is valid.
func strategyWebSearch(ctx context.Context, svc app.Services) (bool, error) {
	probe := strategy.Section{
		Channel:     "email",
		Where:       strategy.Where{Phrases: []string{"probe"}},
		Evidence:    campaign.EvidenceQuotes,
		Angles:      []string{"probe"},
		Steps:       []campaign.Step{{StepNo: 1, OffsetDays: 0, Brief: "probe"}},
		DailyVolume: 1,
	}
	problems, err := svc.Strategy.Validate(ctx, []strategy.Section{probe})
	return len(problems) == 0, err
}
