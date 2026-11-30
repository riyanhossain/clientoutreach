package web

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

type strategyView struct {
	HasBrief     bool
	WebSearch    bool
	SubLead      string
	SubRest      string
	Candidate    *versionCard
	Approved     *versionCard
	Both         bool
	Single       *versionCard
	DictatedText string
	DictateError string
	History      []strategyHistoryRow
}

type versionCard struct {
	ID                       int64
	Version                  int
	Status, StatusLabel      string
	PillClass                string
	OriginLine               string
	Summary                  string
	DictatedText, FailReason string
	Missing                  []string
	Section                  *sectionView
}

type sectionView struct {
	Who                         string
	Places, Categories          []string
	OvertureCategories          []string
	Phrases, Pages              []string
	WebSearch                   bool
	EvidenceLabel, EvidencePill string
	Fit                         string
	Angles                      []string
	Steps                       []campaign.Step
	Strip                       template.HTML
	DailyVolume                 int
	StopWhen, Success           string
}

type strategyHistoryRow struct {
	ID, Version        int64
	When               string
	StatusLabel, Pill  string
	Origin             string
	Note, DictatedText string
	Failed             bool
	FailReason         string
	Editable, CanView  bool
}

func (s *Server) strategyPage(w http.ResponseWriter, r *http.Request) {
	s.renderStrategyPage(w, r, "", "")
}

func (s *Server) renderStrategyPage(w http.ResponseWriter, r *http.Request, dictated, dictateErr string) {
	ctx := r.Context()
	brief, err := s.d.Settings.BotBrief(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	webSearch, err := s.strategyHasWebSearch(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := strategyView{
		HasBrief:     strings.TrimSpace(brief) != "",
		WebSearch:    webSearch,
		DictatedText: dictated,
		DictateError: dictateErr,
	}
	if s.d.Strategy != nil {
		if err := s.loadStrategyVersions(ctx, now, webSearch, &v); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	v.SubLead, v.SubRest = strategySubtitle(v)
	s.render(w, r, "strategy/strategy", v)
}

func (s *Server) loadStrategyVersions(ctx context.Context, now time.Time, webSearch bool, out *strategyView) error {
	approved, hasApproved, err := s.d.Strategy.Approved(ctx)
	if err != nil {
		return err
	}
	latest, hasLatest, err := s.d.Strategy.Latest(ctx)
	if err != nil {
		return err
	}
	all, err := s.d.Strategy.List(ctx)
	if err != nil {
		return err
	}
	numbers := map[int64]int{}
	for _, v := range all {
		numbers[v.ID] = v.Version
	}
	if hasApproved {
		c := cardOfVersion(approved, now, webSearch, numbers)
		out.Approved = &c
	}
	for _, v := range all {
		if v.Status == "writing" || v.Status == "proposed" || (v.Status == "failed" && hasLatest && v.ID == latest.ID) {
			c := cardOfVersion(v, now, webSearch, numbers)
			out.Candidate = &c
			break
		}
	}
	switch {
	case out.Candidate != nil && out.Candidate.Status == "proposed" && out.Approved != nil:
		out.Both = true
	case out.Candidate != nil && out.Candidate.Status == "proposed":
		out.Single = out.Candidate
	case out.Approved != nil:
		out.Single = out.Approved
	}
	for _, v := range all {
		out.History = append(out.History, historyRowOf(v, now, numbers))
	}
	return nil
}

func (s *Server) strategyVersionPage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || s.d.Strategy == nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("edit") == "1" {
		s.strategyEditPage(w, r, id)
		return
	}
	ctx := r.Context()
	v, err := s.d.Strategy.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	webSearch, err := s.strategyHasWebSearch(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	all, err := s.d.Strategy.List(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	numbers := map[int64]int{}
	for _, it := range all {
		numbers[it.ID] = it.Version
	}
	card := cardOfVersion(v, now, webSearch, numbers)
	s.render(w, r, "strategy/version", card)
}

func (s *Server) proposeStrategy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	brief, err := s.d.Settings.BotBrief(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if strings.TrimSpace(brief) == "" {
		http.Redirect(w, r, "/brief", http.StatusSeeOther)
		return
	}
	if _, err := s.d.Strategy.Propose(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/strategy", http.StatusSeeOther)
}

func (s *Server) dictateStrategy(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	brief, err := s.d.Settings.BotBrief(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if strings.TrimSpace(brief) == "" {
		http.Redirect(w, r, "/brief", http.StatusSeeOther)
		return
	}
	text := strings.TrimSpace(r.PostForm.Get("text"))
	if text == "" {
		s.renderStrategyPage(w, r, "", "Write the strategy in your own words first.")
		return
	}
	if _, err := s.d.Strategy.Dictate(ctx, text); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/strategy", http.StatusSeeOther)
}

func (s *Server) approveStrategy(w http.ResponseWriter, r *http.Request) {
	s.decideStrategy(w, r, s.d.Strategy.Approve)
}

func (s *Server) discardStrategy(w http.ResponseWriter, r *http.Request) {
	s.decideStrategy(w, r, s.d.Strategy.Discard)
}

func (s *Server) decideStrategy(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = fn(r.Context(), id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil && strings.Contains(err.Error(), "only a proposed version"):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		s.fail(w, r, err)
	default:
		http.Redirect(w, r, "/strategy", http.StatusSeeOther)
	}
}

func (s *Server) strategyHasWebSearch(ctx context.Context) (bool, error) {
	if s.d.Strategy == nil {
		return false, nil
	}
	probe := strategy.Section{
		Channel:     "email",
		Where:       strategy.Where{Phrases: []string{"probe"}},
		Evidence:    campaign.EvidenceQuotes,
		Angles:      []string{"probe"},
		Steps:       []campaign.Step{{StepNo: 1, OffsetDays: 0, Brief: "probe"}},
		DailyVolume: 1,
	}
	problems, err := s.d.Strategy.Validate(ctx, []strategy.Section{probe})
	if err != nil {
		return false, err
	}
	return len(problems) == 0, nil
}

func cardOfVersion(v strategy.Version, now time.Time, webSearch bool, numbers map[int64]int) versionCard {
	label, pill := strategyStatusLabel(v.Status)
	stamp := v.CreatedAt
	if !v.DecidedAt.IsZero() {
		stamp = v.DecidedAt
	}
	c := versionCard{
		ID:           v.ID,
		Version:      v.Version,
		Status:       v.Status,
		StatusLabel:  label,
		PillClass:    pill,
		OriginLine:   originLabel(v, numbers) + ", " + when(stamp, now),
		Summary:      versionSummary(v),
		DictatedText: v.DictatedText,
		FailReason:   v.FailReason,
		Missing:      v.Missing,
	}
	if len(v.Sections) > 0 {
		sec := sectionViewOf(v.Sections[0], webSearch)
		c.Section = &sec
	}
	return c
}

func sectionViewOf(sec strategy.Section, webSearch bool) sectionView {
	out := sectionView{
		Who:                sec.Who,
		Categories:         sec.Where.Categories,
		OvertureCategories: sec.Where.OvertureCategories,
		Phrases:            sec.Where.Phrases,
		Pages:              sec.Where.Pages,
		WebSearch:          webSearch,
		Fit:                sec.Fit,
		Angles:             sec.Angles,
		Steps:              sec.Steps,
		Strip:              stepsStrip(sec.Steps),
		DailyVolume:        sec.DailyVolume,
		StopWhen:           sec.StopWhen,
		Success:            sec.Success,
	}
	for _, p := range sec.Where.Places {
		out.Places = append(out.Places, p.Name+", "+p.Country)
	}
	if sec.Evidence == campaign.EvidenceSiteCheck {
		out.EvidenceLabel = "Website check"
	} else {
		out.EvidenceLabel, out.EvidencePill = "Quotes from their own site", "data"
	}
	return out
}

func stepsStrip(steps []campaign.Step) template.HTML {
	var planned []message.Message
	for i, st := range steps {
		if st.OffsetDays >= 0 {
			planned = append(planned, message.Message{
				Direction:   "out",
				StepNo:      i + 1,
				ScheduledAt: time.Unix(0, 0).AddDate(0, 0, st.OffsetDays),
			})
		}
	}
	svg, _, _ := sequenceStrip(planned, 220)
	return svg
}
