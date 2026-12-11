package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

func (s *server) getExperiments(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	if svc.Experiments == nil || svc.Campaigns == nil {
		internalError(w, r, fmt.Errorf("experiment services are unavailable"))
		return
	}
	list, err := svc.Experiments.List(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	suggested, err := retireSuggestionCampaigns(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	now := svc.Clock.Now()
	out := experimentsJSON{
		UpdatedAt: now, Running: []experimentJSON{}, Ended: []experimentJSON{},
		MinCounted: results.MinCounted, MinPositive: results.MinPositive,
		SettleDays: results.SettleDays, ShowRateFrom: results.ShowRateFrom,
	}
	for _, e := range list {
		card, err := experimentCard(r.Context(), svc, e, now, suggested[e.CampaignID])
		if err != nil {
			internalError(w, r, err)
			return
		}
		if e.EndedAt.IsZero() {
			out.Running = append(out.Running, card)
		} else {
			out.Ended = append(out.Ended, card)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func retireSuggestionCampaigns(ctx context.Context, svc app.Services) (map[int64]bool, error) {
	out := map[int64]bool{}
	if svc.Improve == nil {
		return out, nil
	}
	suggestions, err := svc.Improve.List(ctx, "open")
	if err != nil {
		return nil, err
	}
	for _, suggestion := range suggestions {
		if suggestion.Kind == improve.KindRetireVariant {
			out[suggestion.CampaignID] = true
		}
	}
	return out, nil
}

func experimentCard(ctx context.Context, svc app.Services, e experiment.Experiment, now time.Time, hasSuggestion bool) (experimentJSON, error) {
	c, _, variants, err := svc.Campaigns.Get(ctx, e.CampaignID)
	if err != nil {
		return experimentJSON{}, err
	}
	out, err := svc.Experiments.Outcome(ctx, e)
	if err != nil {
		return experimentJSON{}, err
	}
	card := experimentJSON{
		CampaignID: e.CampaignID, CampaignName: c.Name, Channel: channelLabel(c.Channel),
		CampaignPaused: c.Status == "paused", StartedAt: e.StartedAt,
		ActiveScope: "leads enrolled while both angles were active",
		Verdict:     out.Verdict.State, VerdictWords: out.Verdict.Words,
		HasSuggestion: hasSuggestion && e.EndedAt.IsZero(),
		Arms:          make([]experimentArmJSON, 0, len(out.Arms)),
	}
	if len(e.VariantIDs) > 2 {
		card.ActiveScope = fmt.Sprintf("leads enrolled while all %d angles were active", len(e.VariantIDs))
	}
	if !e.EndedAt.IsZero() {
		endedAt := e.EndedAt
		card.EndedAt = &endedAt
		card.EndReason = endReasonLabel(e.EndReason)
	} else if out.Verdict.State == "too_early" {
		card.DaysToGo = out.DaysToGo
		card.DaysWords = daysToGoWords(out.DaysToGo, c.Status == "paused")
	}
	briefs := make(map[int64]string, len(variants))
	for _, variant := range variants {
		briefs[variant.ID] = variant.Brief
	}
	for i, arm := range out.Arms {
		waiting := max(0, arm.Contacted-arm.Counted)
		row := experimentArmJSON{
			Name: arm.Name, Brief: briefs[arm.VariantID],
			Enrolled: arm.Enrolled, Contacted: arm.Contacted, Counted: arm.Counted, Waiting: waiting,
			Positive: improvementRate(arm.PositiveRate()),
			Replied:  improvementRate(arm.ReplyRate()),
			Stops:    improvementRate(arm.StopRate()),
		}
		if e.EndedAt.IsZero() && out.Verdict.State == "clear" {
			switch i {
			case out.Verdict.Better:
				row.Tag = "Ahead"
			case out.Verdict.Worse:
				row.Tag = "Behind"
			}
		}
		card.Arms = append(card.Arms, row)
	}
	return card, nil
}

func channelLabel(channel string) string {
	switch channel {
	case "", "email":
		return "Email"
	case "linkedin":
		return "LinkedIn"
	case "x":
		return "X"
	case "reddit":
		return "Reddit"
	case "facebook":
		return "Facebook"
	case "instagram":
		return "Instagram"
	default:
		return channel
	}
}

func endReasonLabel(reason string) string {
	if reason == "angles_changed" {
		return "Angles changed"
	}
	if reason != "" {
		return "Ended"
	}
	return ""
}

func daysToGoWords(days int, paused bool) string {
	switch {
	case days < 0 && paused:
		return "No new leads in the last two weeks (campaign is paused, so days to go cannot be estimated)"
	case days < 0:
		return "No new leads in the last two weeks, so days to go cannot be estimated"
	case days == 0:
		return fmt.Sprintf("Each angle has reached %d counted contacts; waiting for %d positive replies between them",
			results.MinCounted, results.MinPositive)
	case days == 1:
		return "About 1 more day at this pace"
	case days < 10:
		return fmt.Sprintf("About %d more days at this pace", days)
	default:
		weeks := (days + 3) / 7
		if weeks == 1 {
			return fmt.Sprintf("About 1 more week at this pace (%d days)", days)
		}
		if days >= results.SettleDays {
			return fmt.Sprintf("About %d more weeks at this pace (%d days, including %d days for replies to arrive)",
				weeks, days, results.SettleDays)
		}
		return fmt.Sprintf("About %d more weeks at this pace (%d days)", weeks, days)
	}
}
