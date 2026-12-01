package web

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

// maxPositiveBarPer100 is the positive-reply rate per 100 that fills the
// comparison bar on Campaigns (design/out/campaigns.html).
const maxPositiveBarPer100 = 15

type campaignsView struct {
	Days               int
	WindowSubtitle     string
	WindowKPI          string
	Updated            string
	SettleDays         int
	ShowRateFrom       int
	CampaignCountWords string
	TotalEnrolled      string
	TotalContacted     string
	TotalCounted       string
	TotalCountedRaw    int
	TotalWaiting       string
	TotalWaitingRaw    int
	TotalPositive      string
	ChannelsNote       string
	TotalCost          string
	Campaigns          []campaignCompareRow
}

type campaignCompareRow struct {
	ID            int64
	Name          string
	Where         string
	MobileSummary string
	Channel       string
	Status        string
	Enrolled      string
	Contacted     string
	Waiting       string
	Counted       string
	Replies       rateCell
	Positive      rateCell
	Stops         rateCell
	Cost          string
	CostPerPos    string
	PositiveNote  string
}

type rateCell struct {
	TooFew   bool
	Head     string
	Tail     string
	Counts   string
	BarWidth string
}

func (s *Server) resultsService() *results.Service {
	if s.d.Results != nil {
		return s.d.Results
	}
	return results.New(s.d.DB, s.d.Settings, s.d.Clock)
}

func (s *Server) campaignsPage(w http.ResponseWriter, r *http.Request) {
	days := parseCampaignWindowDays(r.URL.Query().Get("days"))
	v, err := s.campaignsCompareView(r.Context(), days)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "campaigns/list", v)
}

func parseCampaignWindowDays(raw string) int {
	switch raw {
	case "30":
		return 30
	case "0":
		return 0
	default:
		return 90
	}
}

func campaignWindowLabels(days int) (subtitle, kpi string) {
	switch days {
	case 30:
		return "last 30 days", "30 days"
	case 0:
		return "all time", "all time"
	default:
		return "last 90 days", "90 days"
	}
}

func (s *Server) campaignsByID(ctx context.Context) (map[int64]campaign.Campaign, error) {
	byID := map[int64]campaign.Campaign{}
	if s.d.Campaigns == nil {
		return byID, nil
	}
	all, err := s.d.Campaigns.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		byID[c.ID] = c
	}
	return byID, nil
}

func (s *Server) campaignsCompareView(ctx context.Context, days int) (campaignsView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return campaignsView{}, err
	}
	var from time.Time
	if days > 0 {
		from = s.d.Clock.Now().AddDate(0, 0, -days)
	}
	arms, err := s.resultsService().Campaigns(ctx, from, time.Time{})
	if err != nil {
		return campaignsView{}, err
	}
	byID, err := s.campaignsByID(ctx)
	if err != nil {
		return campaignsView{}, err
	}

	sub, kpi := campaignWindowLabels(days)
	v := campaignsView{
		Days:               days,
		WindowSubtitle:     sub,
		WindowKPI:          kpi,
		Updated:            now.Format("15:04"),
		SettleDays:         results.SettleDays,
		ShowRateFrom:       results.ShowRateFrom,
		CampaignCountWords: countOf(len(arms), "campaign", "campaigns"),
	}

	var totalEnrolled, totalContacted, totalCounted, totalPositive int
	var totalCost int64
	var channels []string
	for _, a := range arms {
		row := buildCampaignCompareRow(a, byID[a.CampaignID])
		v.Campaigns = append(v.Campaigns, row)
		if !slices.Contains(channels, row.Channel) {
			channels = append(channels, row.Channel)
		}
		totalEnrolled += a.Enrolled
		totalContacted += a.Contacted
		totalCounted += a.Counted
		totalPositive += a.Positive
		totalCost += a.CostMicros
	}

	waiting := max(totalContacted-totalCounted, 0)
	v.TotalEnrolled = comma(totalEnrolled)
	v.TotalContacted = comma(totalContacted)
	v.TotalCounted = comma(totalCounted)
	v.TotalCountedRaw = totalCounted
	v.TotalWaiting = comma(waiting)
	v.TotalWaitingRaw = waiting
	v.TotalPositive = comma(totalPositive)
	v.TotalCost = money(totalCost)
	v.ChannelsNote = campaignChannelsNote(channels, len(arms))
	return v, nil
}

func buildCampaignCompareRow(a results.Arm, c campaign.Campaign) campaignCompareRow {
	ch := campaignChannelLabel(c.Channel)
	st := statusLabel(c.Status)
	waiting := max(a.Contacted-a.Counted, 0)
	cost := money(a.CostMicros)
	posRange := a.PositiveRate()
	posWords := posRange.Words()

	var mobileSummary string
	if a.Counted >= results.ShowRateFrom {
		mobileSummary = fmt.Sprintf("%s · %s · %s counted (%s waiting) · %s positive · %s",
			ch, st, comma(a.Counted), comma(waiting), posWords, cost)
	} else {
		mobileSummary = fmt.Sprintf("%s · %s · %s (%s waiting) · %s",
			ch, st, posWords, comma(waiting), cost)
	}

	var costPerPos string
	posNote := "0 positive yet"
	if a.Positive > 0 {
		costPerPos = money((a.CostMicros + int64(a.Positive)/2) / int64(a.Positive))
		posNote = fmt.Sprintf("%s positive", comma(a.Positive))
	}

	return campaignCompareRow{
		ID:            a.CampaignID,
		Name:          cmp.Or(c.Name, a.Name),
		Where:         campaignWhere(c),
		MobileSummary: mobileSummary,
		Channel:       ch,
		Status:        st,
		Enrolled:      comma(a.Enrolled),
		Contacted:     comma(a.Contacted),
		Waiting:       comma(waiting),
		Counted:       comma(a.Counted),
		Replies:       rateCellOf(a.ReplyRate(), false),
		Positive:      rateCellOf(posRange, true),
		Stops:         rateCellOf(a.StopRate(), false),
		Cost:          cost,
		CostPerPos:    costPerPos,
		PositiveNote:  posNote,
	}
}

func rateCellOf(r results.Range, withBar bool) rateCell {
	words := r.Words()
	if r.Of < results.ShowRateFrom {
		head, tail, _ := strings.Cut(words, ": ")
		return rateCell{TooFew: true, Head: head + ":", Tail: tail}
	}
	head, tail, _ := strings.Cut(words, " (")
	cell := rateCell{
		Head:   head,
		Tail:   "(" + tail,
		Counts: fmt.Sprintf("%s of %s", comma(r.Count), comma(r.Of)),
	}
	if withBar {
		per100 := math.Round(100 * float64(r.Count) / float64(r.Of))
		pct := min(per100/maxPositiveBarPer100*100, 100)
		cell.BarWidth = fmt.Sprintf("%.1f%%", pct)
	}
	return cell
}

func campaignChannelLabel(ch string) string {
	if ch == "" || ch == "email" {
		return "Email"
	}
	return networkName(ch)
}

func campaignChannelsNote(channels []string, total int) string {
	if total == 1 && len(channels) == 1 {
		return "in 1 " + channels[0] + " campaign"
	}
	if len(channels) > 0 {
		return "across " + andList(channels) + " campaigns"
	}
	return ""
}

func campaignWhere(c campaign.Campaign) string {
	countries := strings.Join(c.Countries, ", ")
	var cfg campaign.SourceConfig
	hasCfg := len(c.SourceConfig) > 0 && json.Unmarshal(c.SourceConfig, &cfg) == nil
	switch c.Source {
	case "posts":
		if !hasCfg || len(cfg.Phrases) == 0 {
			return joinNonEmpty(" · ", "Public posts", countries)
		}
		return joinNonEmpty(" · ", "Posts", count(len(cfg.Phrases), "search phrase", "search phrases"), countries)
	case "osm":
		var places []string
		if hasCfg {
			for _, a := range cfg.Areas {
				if a.Name != "" {
					places = append(places, a.Name)
				}
			}
		}
		return joinNonEmpty(" · ", strings.Join(places, ", "), countries)
	case "web":
		return joinNonEmpty(" · ", "Web search", countries)
	default:
		return countries
	}
}

func comma(n int) string {
	s := strconv.Itoa(n)
	neg := ""
	if strings.HasPrefix(s, "-") {
		neg, s = "-", s[1:]
	}
	if len(s) <= 3 {
		return neg + s
	}
	var b strings.Builder
	b.WriteString(neg)
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
