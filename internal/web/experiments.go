package web

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

type experimentsView struct {
	SubLead     string
	MinCounted  int
	MinPositive int
	Updated     string
	Running     []experimentCard
	Ended       []experimentCard
}

type experimentCard struct {
	CampaignID       int64
	CampaignName     string
	Channel          string
	CampaignPaused   bool
	VerdictState     string
	VerdictLabel     string
	VerdictPillClass string
	VerdictWords     string
	DaysWords        string
	StartedAt        string
	EndedAt          string
	ActiveScope      string
	EndReasonLabel   string
	HasSuggestion    bool
	Arms             []experimentArmRow
}

type experimentArmRow struct {
	Name       string
	Brief      string
	TagLabel   string
	TagClass   string
	MobileLine string
	Enrolled   int
	Counted    int
	Waiting    int
	Positive   rateView
	Replied    rateView
	Stops      rateView
}

type rateView struct {
	TooFew bool
	Counts string
	Per100 string
	Likely string
	HasBar bool
	BarPct int
}

type experimentCampaignMeta struct {
	name    string
	channel string
	paused  bool
	briefs  map[int64]string
}

func (s *Server) experimentsPage(w http.ResponseWriter, r *http.Request) {
	v, err := s.buildExperimentsView(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "experiments/experiments", v)
}

func (s *Server) buildExperimentsView(ctx context.Context) (experimentsView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return experimentsView{}, err
	}
	v := experimentsView{
		SubLead:     "No experiments yet.",
		MinCounted:  results.MinCounted,
		MinPositive: results.MinPositive,
		Updated:     now.Format("15:04"),
	}
	if s.d.Experiments == nil {
		return v, nil
	}
	list, err := s.d.Experiments.List(ctx)
	if err != nil {
		return experimentsView{}, err
	}
	if len(list) == 0 {
		return v, nil
	}

	suggestCampaigns, err := s.openRetireSuggestions(ctx)
	if err != nil {
		return experimentsView{}, err
	}
	campaigns := map[int64]experimentCampaignMeta{}
	for _, e := range list {
		meta, ok := campaigns[e.CampaignID]
		if !ok {
			meta, err = s.loadExperimentCampaign(ctx, e.CampaignID)
			if err != nil {
				return experimentsView{}, err
			}
			campaigns[e.CampaignID] = meta
		}
		out, err := s.d.Experiments.Outcome(ctx, e)
		if err != nil {
			return experimentsView{}, err
		}
		card := buildExperimentCard(e, out, meta, now, suggestCampaigns[e.CampaignID])
		if e.EndedAt.IsZero() {
			v.Running = append(v.Running, card)
		} else {
			v.Ended = append(v.Ended, card)
		}
	}
	v.SubLead = fmt.Sprintf("%s and %d ended.", count(len(v.Running), "running experiment", "running experiments"), len(v.Ended))
	return v, nil
}

func (s *Server) openRetireSuggestions(ctx context.Context) (map[int64]bool, error) {
	out := map[int64]bool{}
	if s.d.Improve == nil {
		return out, nil
	}
	open, err := s.d.Improve.List(ctx, "open")
	if err != nil {
		return nil, err
	}
	for _, sg := range open {
		if sg.Kind == improve.KindRetireVariant {
			out[sg.CampaignID] = true
		}
	}
	return out, nil
}

func (s *Server) loadExperimentCampaign(ctx context.Context, id int64) (experimentCampaignMeta, error) {
	meta := experimentCampaignMeta{channel: "Email", briefs: map[int64]string{}}
	if s.d.Campaigns == nil {
		return meta, nil
	}
	c, _, variants, err := s.d.Campaigns.Get(ctx, id)
	if err != nil {
		return experimentCampaignMeta{}, err
	}
	meta.name = c.Name
	meta.channel = experimentChannelLabel(c.Channel)
	meta.paused = c.Status == "paused"
	for _, v := range variants {
		meta.briefs[v.ID] = v.Brief
	}
	return meta, nil
}

func buildExperimentCard(e experiment.Experiment, out experiment.Outcome, meta experimentCampaignMeta, now time.Time, hasSuggestion bool) experimentCard {
	running := e.EndedAt.IsZero()
	vLabel, vClass := verdictBadge(out.Verdict.State)
	scope := "both angles were active"
	if len(e.VariantIDs) > 2 {
		scope = fmt.Sprintf("all %d angles were active", len(e.VariantIDs))
	}
	card := experimentCard{
		CampaignID:       e.CampaignID,
		CampaignName:     meta.name,
		Channel:          meta.channel,
		CampaignPaused:   meta.paused,
		VerdictState:     out.Verdict.State,
		VerdictLabel:     vLabel,
		VerdictPillClass: vClass,
		VerdictWords:     out.Verdict.Words,
		StartedAt:        formatExperimentDate(e.StartedAt, now),
		ActiveScope:      scope,
		EndReasonLabel:   endReasonWords(e.EndReason),
		HasSuggestion:    running && hasSuggestion,
	}
	if !running {
		card.EndedAt = formatExperimentDate(e.EndedAt, now)
	} else if out.Verdict.State == "too_early" {
		card.DaysWords = daysToGoWords(out.DaysToGo, meta.paused)
	}
	card.Arms = make([]experimentArmRow, len(out.Arms))
	for i, a := range out.Arms {
		waiting := max(0, a.Contacted-a.Counted)
		row := experimentArmRow{
			Name:       a.Name,
			Brief:      meta.briefs[a.VariantID],
			MobileLine: mobileArmLine(a, waiting),
			Enrolled:   a.Enrolled,
			Counted:    a.Counted,
			Waiting:    waiting,
			Positive:   buildRateView(a.PositiveRate(), running),
			Replied:    buildRateView(a.ReplyRate(), false),
			Stops:      buildRateView(a.StopRate(), false),
		}
		if running && out.Verdict.State == "clear" {
			switch i {
			case out.Verdict.Better:
				row.TagLabel, row.TagClass = "Ahead", "pos"
			case out.Verdict.Worse:
				row.TagLabel = "Behind"
			}
		}
		card.Arms[i] = row
	}
	return card
}

func experimentChannelLabel(ch string) string {
	if ch == "" || ch == "email" {
		return "Email"
	}
	return networkName(ch)
}

func verdictBadge(state string) (string, string) {
	switch state {
	case "clear":
		return "Clear difference", "pos"
	case "mixed":
		return "Mixed", "warn"
	case "no_clear_difference":
		return "No clear difference", ""
	default:
		return "Too early", ""
	}
}

func daysToGoWords(days int, paused bool) string {
	switch {
	case days < 0 && paused:
		return "no new leads in the last two weeks (campaign is paused, so days to go cannot be estimated)"
	case days < 0:
		return "no new leads in the last two weeks, so days to go cannot be estimated"
	case days == 0:
		return fmt.Sprintf("each angle has reached %d counted contacts; waiting for %d positive replies between them",
			results.MinCounted, results.MinPositive)
	case days == 1:
		return "about 1 more day at this pace"
	case days < 10:
		return fmt.Sprintf("about %d more days at this pace", days)
	default:
		weeks := (days + 3) / 7
		if weeks == 1 {
			return fmt.Sprintf("about 1 more week at this pace (%d days)", days)
		}
		if days >= results.SettleDays {
			return fmt.Sprintf("about %d more weeks at this pace (%d days, including %d days for replies to arrive)",
				weeks, days, results.SettleDays)
		}
		return fmt.Sprintf("about %d more weeks at this pace (%d days)", weeks, days)
	}
}

func buildRateView(r results.Range, withBar bool) rateView {
	words := r.Words()
	if r.Of < results.ShowRateFrom {
		counts, _, _ := strings.Cut(words, " ")
		if p, _, ok := strings.Cut(words, ":"); ok {
			counts = p + ":"
		}
		return rateView{TooFew: true, Counts: counts}
	}
	per100, rest, _ := strings.Cut(words, " (")
	rv := rateView{
		Counts: fmt.Sprintf("%d of %d", r.Count, r.Of),
		Per100: per100,
		Likely: strings.TrimSuffix(rest, ")"),
		HasBar: withBar,
	}
	if withBar {
		pct := 100 * float64(r.Count) / float64(r.Of)
		rv.BarPct = min(100, int(math.Round(pct))*100/20)
	}
	return rv
}

func mobileArmLine(a results.Arm, waiting int) string {
	if a.Counted < results.ShowRateFrom {
		return fmt.Sprintf("%s (%d waiting)", a.PositiveRate().Words(), waiting)
	}
	return fmt.Sprintf("%d counted · %s positive · %s stops",
		a.Counted, a.PositiveRate().Words(), a.StopRate().Words())
}

func formatExperimentDate(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Year() != now.Year() {
		return t.Format("Mon 2 Jan 2006")
	}
	return t.Format("Mon 2 Jan")
}

func endReasonWords(reason string) string {
	switch reason {
	case "angles_changed":
		return "Angles changed"
	case "":
		return ""
	default:
		return "Ended"
	}
}
