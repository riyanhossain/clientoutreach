package web

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

const staleSuggestionMessage = "This campaign changed after the suggestion was made, so it wasn't applied."

func (s *Server) suggestionsPage(w http.ResponseWriter, r *http.Request) {
	noticeKind := r.URL.Query().Get("notice")
	noticeID, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	v, err := s.buildSuggestionsView(r.Context(), noticeKind, noticeID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "suggestions/suggestions", v)
}

func (s *Server) applySuggestion(w http.ResponseWriter, r *http.Request) {
	if s.d.Improve == nil {
		http.NotFound(w, r)
		return
	}
	id, ok := pathID(w, r)
	if !ok || id <= 0 {
		if ok {
			http.NotFound(w, r)
		}
		return
	}
	err := s.d.Improve.Apply(r.Context(), id)
	switch {
	case err == nil:
		http.Redirect(w, r, fmt.Sprintf("/suggestions?notice=applied&id=%d", id), http.StatusSeeOther)
	case errors.Is(err, improve.ErrStale):
		http.Redirect(w, r, fmt.Sprintf("/suggestions?notice=stale&id=%d", id), http.StatusSeeOther)
	case errors.Is(err, improve.ErrNotOpen):
		http.Redirect(w, r, fmt.Sprintf("/suggestions?notice=decided&id=%d", id), http.StatusSeeOther)
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
	if s.d.Improve == nil {
		http.NotFound(w, r)
		return
	}
	id, ok := pathID(w, r)
	if !ok || id <= 0 {
		if ok {
			http.NotFound(w, r)
		}
		return
	}
	err := s.d.Improve.Dismiss(r.Context(), id)
	switch {
	case err == nil:
		http.Redirect(w, r, fmt.Sprintf("/suggestions?notice=dismissed&id=%d", id), http.StatusSeeOther)
	case errors.Is(err, improve.ErrNotOpen):
		http.Redirect(w, r, fmt.Sprintf("/suggestions?notice=decided&id=%d", id), http.StatusSeeOther)
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) buildSuggestionsView(ctx context.Context, noticeKind string, noticeID int64) (suggestionsView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return suggestionsView{}, err
	}
	thisWeek, err := s.resultsService().WeekStart(ctx, now)
	if err != nil {
		return suggestionsView{}, err
	}
	v := suggestionsView{
		SettleDays:     results.SettleDays,
		QuietDays:      improve.QuietDays,
		NextReviewDate: thisWeek.AddDate(0, 0, 7).Format("Mon 2 Jan"),
	}
	if s.d.Improve == nil {
		fillSuggestionsSubtitle(&v)
		return v, nil
	}

	rev, hasReview, err := s.d.Improve.FindLatestReview(ctx)
	if err != nil {
		return suggestionsView{}, err
	}
	all, err := s.d.Improve.List(ctx, "")
	if err != nil {
		return suggestionsView{}, err
	}
	campaigns, err := s.loadSuggestionCampaigns(ctx, rev, all)
	if err != nil {
		return suggestionsView{}, err
	}
	throughByID, err := s.appliedThroughByID(ctx, all)
	if err != nil {
		return suggestionsView{}, err
	}

	if hasReview {
		rv := buildReviewView(rev, campaigns, now.Location())
		v.Review = &rv
	}
	v.Open, v.Past = splitSuggestions(all, campaigns, throughByID, now.Location())
	v.OpenCount = len(v.Open)
	if noticeKind != "" && noticeID > 0 {
		v.Notice = s.buildSuggestionNotice(ctx, noticeKind, noticeID, campaigns, now.Location())
	}
	fillSuggestionsSubtitle(&v)
	return v, nil
}

func splitSuggestions(all []improve.Suggestion, campaigns map[int64]campaign.Campaign, throughByID map[int64]string, loc *time.Location) ([]suggestionCard, []pastSuggestionRow) {
	var openList, pastList []improve.Suggestion
	for _, sg := range all {
		if sg.Status == "open" {
			openList = append(openList, sg)
		} else {
			pastList = append(pastList, sg)
		}
	}
	slices.SortFunc(pastList, func(a, b improve.Suggestion) int {
		return cmp.Or(b.DecidedAt.Compare(a.DecidedAt), cmp.Compare(b.ID, a.ID))
	})
	var open []suggestionCard
	for i, sg := range openList {
		c, hasCampaign := campaigns[sg.CampaignID]
		open = append(open, buildOpenSuggestionCard(sg, c, hasCampaign, i == 0, loc))
	}
	var past []pastSuggestionRow
	for _, sg := range pastList {
		c, hasCampaign := campaigns[sg.CampaignID]
		past = append(past, buildPastSuggestionRow(sg, c, hasCampaign, throughByID[sg.ID], loc))
	}
	return open, past
}

func (s *Server) loadSuggestionCampaigns(ctx context.Context, rev improve.Review, all []improve.Suggestion) (map[int64]campaign.Campaign, error) {
	out := map[int64]campaign.Campaign{}
	if s.d.Campaigns == nil {
		return out, nil
	}
	load := func(id int64) error {
		if id == 0 {
			return nil
		}
		if _, seen := out[id]; seen {
			return nil
		}
		c, _, _, err := s.d.Campaigns.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out[id] = c
		return nil
	}
	for _, cw := range rev.Campaigns {
		if err := load(cw.CampaignID); err != nil {
			return nil, err
		}
	}
	for _, sg := range all {
		if err := load(sg.CampaignID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Server) appliedThroughByID(ctx context.Context, all []improve.Suggestion) (map[int64]string, error) {
	out := map[int64]string{}
	if s.d.Log == nil {
		return out, nil
	}
	hasApplied := false
	for _, sg := range all {
		if sg.Status == "applied" {
			hasApplied = true
			break
		}
	}
	if !hasApplied {
		return out, nil
	}
	entries, err := s.d.Log.List(ctx, actionlog.Filter{Types: []string{actionlog.SuggestionApplied}})
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		idFloat, ok := e.Detail["suggestion_id"].(float64)
		through, _ := e.Detail["through"].(string)
		if ok && through != "" {
			out[int64(idFloat)] = through
		}
	}
	return out, nil
}

func (s *Server) buildSuggestionNotice(ctx context.Context, kind string, id int64, campaigns map[int64]campaign.Campaign, loc *time.Location) *suggestionNotice {
	sg, err := s.d.Improve.Get(ctx, id)
	if err != nil {
		return nil
	}
	c, ok := campaigns[sg.CampaignID]
	if !ok && s.d.Campaigns != nil {
		if got, _, _, getErr := s.d.Campaigns.Get(ctx, sg.CampaignID); getErr == nil {
			c = got
		}
	}
	name := cmp.Or(c.Name, fmt.Sprintf("Campaign %d", sg.CampaignID))
	return formatSuggestionNotice(kind, sg, name, loc)
}
