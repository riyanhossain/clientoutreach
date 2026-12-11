package api

import (
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

type settingChange struct {
	key   string
	value any
}

type invalidSetting struct {
	field string
	err   error
}

func (e invalidSetting) Error() string { return e.err.Error() }
func (e invalidSetting) Unwrap() error { return e.err }

type workingHoursResponse struct {
	Timezone  string         `json:"timezone"`
	StartHour int            `json:"start_hour"`
	EndHour   int            `json:"end_hour"`
	Weekdays  []time.Weekday `json:"weekdays"`
}

type capResponse struct {
	Channel string `json:"channel"`
	Action  string `json:"action"`
	PerDay  int    `json:"per_day"`
}

// storedRamp is email_ramp as the settings table holds it (settings/defaults.go):
// Go field names, no tags. It converts to and from emailRamp, the API's shape.
type storedRamp struct{ StartPerDay, EndPerDay, Days int }

type emailRamp struct {
	StartPerDay int `json:"start_per_day"`
	EndPerDay   int `json:"end_per_day"`
	Days        int `json:"days"`
}

type settingsResponse struct {
	WorkingHours       workingHoursResponse `json:"working_hours"`
	Caps               []capResponse        `json:"caps"`
	EmailRamp          emailRamp            `json:"email_ramp"`
	DailyBudgetMicros  int64                `json:"llm_daily_budget_micros"`
	FollowUpNotNowDays int                  `json:"follow_up_not_now_days"`
	Models             map[string]string    `json:"llm_models"`
	SendWithoutReview  bool                 `json:"send_without_review"`
	// WillStart are the campaigns that send without review at once when it
	// is turned on.
	WillStart []willStartCampaign `json:"will_start"`
}

type willStartCampaign struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type workingHoursInput struct {
	Timezone  string         `json:"timezone"`
	StartHour int            `json:"start_hour"`
	EndHour   int            `json:"end_hour"`
	Weekdays  []time.Weekday `json:"weekdays"`
}

type capInput struct {
	Channel string `json:"channel"`
	Action  string `json:"action"`
	PerDay  int    `json:"per_day"`
}

type settingsPatch struct {
	WorkingHours       *workingHoursInput `json:"working_hours"`
	Caps               *[]capInput        `json:"caps"`
	EmailRamp          *emailRamp         `json:"email_ramp"`
	DailyBudgetMicros  *int64             `json:"llm_daily_budget_micros"`
	FollowUpNotNowDays *int               `json:"follow_up_not_now_days"`
	Models             *map[string]string `json:"llm_models"`
	SendWithoutReview  *bool              `json:"send_without_review"`
}

type ownerProfilePayload struct {
	Name            string          `json:"name"`
	BusinessName    string          `json:"business_name"`
	BusinessAddress string          `json:"business_address"`
	BookingURL      string          `json:"booking_url"`
	Services        []string        `json:"services"`
	Technologies    []string        `json:"technologies"`
	Portfolio       []portfolioItem `json:"portfolio"`
	PriceRanges     []priceRange    `json:"price_ranges"`
	Availability    string          `json:"availability"`
	ToneExamples    []string        `json:"tone_examples"`
}

type profileResponse ownerProfilePayload

type portfolioItem struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Summary string `json:"summary"`
}

type priceRange struct {
	Service  string `json:"service"`
	From     int    `json:"from"`
	To       int    `json:"to"`
	Currency string `json:"currency"`
}

type countryResponse struct {
	Code       string             `json:"code"`
	Name       string             `json:"name"`
	Tier       int                `json:"tier"`
	EmailMode  settings.EmailMode `json:"email_mode"`
	Note       string             `json:"note"`
	VerifiedAt *time.Time         `json:"verified_at,omitempty"`
}

type countriesResponse struct {
	On        int               `json:"on"`
	Total     int               `json:"total"`
	Countries []countryResponse `json:"countries"`
}

type countryPatch struct {
	EmailMode settings.EmailMode `json:"email_mode"`
	Note      string             `json:"note"`
}
