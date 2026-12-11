package api

import "time"

type suggestionsJSON struct {
	UpdatedAt    time.Time        `json:"updated_at"`
	SettleDays   int              `json:"settle_days"`
	QuietDays    int              `json:"quiet_days"`
	NextReviewAt time.Time        `json:"next_review_at"`
	OpenCount    int              `json:"open_count"`
	Review       *reviewJSON      `json:"review,omitempty"`
	Open         []suggestionJSON `json:"open"`
	Past         []suggestionJSON `json:"past"`
}

type reviewJSON struct {
	ID        int64                   `json:"id"`
	WeekAt    time.Time               `json:"week_at"`
	CreatedAt time.Time               `json:"created_at"`
	Campaigns []reviewCampaignJSON    `json:"campaigns"`
	Quality   []qualityRowJSON        `json:"quality"`
	Totals    reviewQualityTotalsJSON `json:"totals"`
	Notes     []string                `json:"notes"`
}

type reviewCampaignJSON struct {
	CampaignID  int64                 `json:"campaign_id"`
	Name        string                `json:"name"`
	Status      string                `json:"status"`
	Activity    reviewActivityJSON    `json:"activity"`
	Recent      reviewArmJSON         `json:"recent"`
	Earlier     reviewArmJSON         `json:"earlier"`
	Trend       string                `json:"trend"`
	TrendBetter int                   `json:"trend_better"`
	TrendWords  string                `json:"trend_words"`
	Experiment  *reviewExperimentJSON `json:"experiment,omitempty"`
}

type reviewQualityTotalsJSON struct {
	Decided       int                 `json:"decided"`
	Unchanged     int                 `json:"unchanged"`
	Edited        int                 `json:"edited"`
	Rejected      int                 `json:"rejected"`
	Trusted       int                 `json:"trusted"`
	UnchangedRate improvementRateJSON `json:"unchanged_rate"`
	EditedRate    improvementRateJSON `json:"edited_rate"`
	RejectedRate  improvementRateJSON `json:"rejected_rate"`
}

type reviewActivityJSON struct {
	FirstContacts int `json:"first_contacts"`
	Replies       int `json:"replies"`
	Positive      int `json:"positive"`
	Stops         int `json:"stops"`
}

type reviewArmJSON struct {
	Enrolled  int                 `json:"enrolled"`
	Contacted int                 `json:"contacted"`
	Counted   int                 `json:"counted"`
	Positive  int                 `json:"positive"`
	Replied   int                 `json:"replied"`
	Stops     int                 `json:"stops"`
	Rate      improvementRateJSON `json:"rate"`
}

type reviewExperimentJSON struct {
	Verdict string `json:"verdict"`
	Words   string `json:"words"`
}

type suggestionJSON struct {
	ID           int64                  `json:"id"`
	CampaignID   int64                  `json:"campaign_id"`
	CampaignName string                 `json:"campaign_name"`
	Kind         string                 `json:"kind"`
	Status       string                 `json:"status"`
	CreatedAt    time.Time              `json:"created_at"`
	DecidedAt    *time.Time             `json:"decided_at,omitempty"`
	VariantID    int64                  `json:"variant_id,omitempty"`
	StepNo       int                    `json:"step_no,omitempty"`
	NewName      string                 `json:"new_name,omitempty"`
	NewBrief     string                 `json:"new_brief,omitempty"`
	Before       suggestionBeforeJSON   `json:"before"`
	Evidence     suggestionEvidenceJSON `json:"evidence"`
}

type suggestionBeforeJSON struct {
	Angles []suggestionAngleJSON `json:"angles"`
	Steps  []suggestionStepJSON  `json:"steps"`
}

type suggestionAngleJSON struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Brief string `json:"brief"`
}

type suggestionStepJSON struct {
	StepNo     int    `json:"step_no"`
	OffsetDays int    `json:"offset_days"`
	Brief      string `json:"brief"`
}

type suggestionEvidenceJSON struct {
	From    time.Time                `json:"from"`
	To      time.Time                `json:"to"`
	Arms    []suggestionArmJSON      `json:"arms"`
	Verdict suggestionVerdictJSON    `json:"verdict"`
	Steps   []suggestionStepEditJSON `json:"steps"`
	Reasons []suggestionReasonJSON   `json:"reasons"`
}

type suggestionArmJSON struct {
	Name         string              `json:"name"`
	Enrolled     int                 `json:"enrolled"`
	Contacted    int                 `json:"contacted"`
	Counted      int                 `json:"counted"`
	Replied      int                 `json:"replied"`
	Positive     int                 `json:"positive"`
	Stops        int                 `json:"stops"`
	PositiveRate improvementRateJSON `json:"positive_rate"`
	ReplyRate    improvementRateJSON `json:"reply_rate"`
	StopRate     improvementRateJSON `json:"stop_rate"`
}

type suggestionVerdictJSON struct {
	State  string `json:"state"`
	Better int    `json:"better"`
	Worse  int    `json:"worse"`
	Words  string `json:"words"`
}

type suggestionStepEditJSON struct {
	StepNo  int `json:"step_no"`
	Decided int `json:"decided"`
	Edited  int `json:"edited"`
}

type suggestionReasonJSON struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}
