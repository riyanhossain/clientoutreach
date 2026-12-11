package api

import "time"

type qualityJSON struct {
	UpdatedAt        time.Time           `json:"updated_at"`
	Days             int                 `json:"days"`
	Rows             []qualityRowJSON    `json:"rows"`
	Totals           qualityTotalsJSON   `json:"totals"`
	Reasons          []qualityReasonJSON `json:"reasons"`
	Checks           qualityChecksJSON   `json:"checks"`
	StepEdits        []qualityStepJSON   `json:"step_edits"`
	TrustedCampaigns []string            `json:"trusted_campaigns"`
	ShowRateFrom     int                 `json:"show_rate_from"`
}

type qualityRowJSON struct {
	Kind          string              `json:"kind"`
	PromptID      string              `json:"prompt_id"`
	PromptVersion int                 `json:"prompt_version"`
	Unchanged     int                 `json:"unchanged"`
	Edited        int                 `json:"edited"`
	Rejected      int                 `json:"rejected"`
	Trusted       int                 `json:"trusted"`
	Decided       int                 `json:"decided"`
	UnchangedRate improvementRateJSON `json:"unchanged_rate"`
	EditedRate    improvementRateJSON `json:"edited_rate"`
	RejectedRate  improvementRateJSON `json:"rejected_rate"`
}

type qualityTotalsJSON struct {
	Unchanged     int                 `json:"unchanged"`
	Edited        int                 `json:"edited"`
	Rejected      int                 `json:"rejected"`
	Trusted       int                 `json:"trusted"`
	Decided       int                 `json:"decided"`
	UnchangedRate improvementRateJSON `json:"unchanged_rate"`
}

type qualityReasonJSON struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

type qualityChecksJSON struct {
	FactChecked  int                 `json:"fact_checked"`
	FactPassed   int                 `json:"fact_passed"`
	Held         int                 `json:"held"`
	MissingFacts int                 `json:"missing_facts"`
	Rate         improvementRateJSON `json:"rate"`
}

type qualityStepJSON struct {
	CampaignID int64               `json:"campaign_id"`
	Campaign   string              `json:"campaign"`
	StepNo     int                 `json:"step_no"`
	OffsetDays int                 `json:"offset_days"`
	HasOffset  bool                `json:"has_offset"`
	Decided    int                 `json:"decided"`
	Edited     int                 `json:"edited"`
	Flagged    bool                `json:"flagged"`
	Rate       improvementRateJSON `json:"rate"`
}
