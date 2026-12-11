package api

import (
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

type improvementRateJSON struct {
	Count int     `json:"count"`
	Of    int     `json:"of"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
	Words string  `json:"words"`
}

type experimentsJSON struct {
	UpdatedAt    time.Time        `json:"updated_at"`
	Running      []experimentJSON `json:"running"`
	Ended        []experimentJSON `json:"ended"`
	MinCounted   int              `json:"min_counted"`
	MinPositive  int              `json:"min_positive"`
	SettleDays   int              `json:"settle_days"`
	ShowRateFrom int              `json:"show_rate_from"`
}

type experimentJSON struct {
	CampaignID     int64               `json:"campaign_id"`
	CampaignName   string              `json:"campaign_name"`
	Channel        string              `json:"channel"`
	CampaignPaused bool                `json:"campaign_paused"`
	StartedAt      time.Time           `json:"started_at"`
	EndedAt        *time.Time          `json:"ended_at,omitempty"`
	ActiveScope    string              `json:"active_scope"`
	EndReason      string              `json:"end_reason,omitempty"`
	HasSuggestion  bool                `json:"has_suggestion"`
	Verdict        string              `json:"verdict"`
	VerdictWords   string              `json:"verdict_words"`
	DaysToGo       int                 `json:"days_to_go,omitempty"`
	DaysWords      string              `json:"days_words,omitempty"`
	Arms           []experimentArmJSON `json:"arms"`
}

type experimentArmJSON struct {
	Name      string              `json:"name"`
	Brief     string              `json:"brief"`
	Tag       string              `json:"tag,omitempty"`
	Enrolled  int                 `json:"enrolled"`
	Contacted int                 `json:"contacted"`
	Counted   int                 `json:"counted"`
	Waiting   int                 `json:"waiting"`
	Positive  improvementRateJSON `json:"positive"`
	Replied   improvementRateJSON `json:"replied"`
	Stops     improvementRateJSON `json:"stops"`
}

func improvementRate(r results.Range) improvementRateJSON {
	return improvementRateJSON{Count: r.Count, Of: r.Of, Low: r.Low, High: r.High, Words: r.Words()}
}
