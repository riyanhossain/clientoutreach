package api

import "time"

// The JSON the Overview screens read: every agent together, and one agent.

type overviewJSON struct {
	UpdatedAt  time.Time      `json:"updated_at"`
	Totals     totalsJSON     `json:"totals"`
	Agents     []agentRowJSON `json:"agents"`
	SentPerDay []dayJSON      `json:"sent_per_day"`
	Needs      []needJSON     `json:"needs"` // the most urgent few
	NeedsTotal int            `json:"needs_total"`
	Service    *serviceJSON   `json:"service"` // null when nothing sampled it lately
}

// totalsJSON are the KPIs. Each is the sum of the agents' rows; NeedsYou
// also counts stopped browser accounts, which belong to no one agent.
type totalsJSON struct {
	NeedsYou     int   `json:"needs_you"`
	EmailsSent   int   `json:"emails_sent"`
	EmailCap     int   `json:"email_cap"`
	Replies      int   `json:"replies"`
	Positive     int   `json:"positive"`
	SpendMicros  int64 `json:"spend_micros"`
	BudgetMicros int64 `json:"budget_micros"`
}

type agentRowJSON struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Goal         string `json:"goal"`
	State        string `json:"state"` // "running", "planning" (no strategy yet), "paused" or "stopped"
	EmailsSent   int    `json:"emails_sent"`
	EmailCap     int    `json:"email_cap"`
	LeadsReady   int    `json:"leads_ready"`
	Replies      int    `json:"replies"`
	Positive     int    `json:"positive"`
	SpendMicros  int64  `json:"spend_micros"`
	BudgetMicros int64  `json:"budget_micros"`
	NeedsYou     int    `json:"needs_you"`
}

type dayJSON struct {
	Day    string `json:"day"` // YYYY-MM-DD
	Emails int    `json:"emails"`
}

type serviceJSON struct {
	At       time.Time `json:"at"`
	MemBytes int64     `json:"mem_bytes"`
	CPUMilli int       `json:"cpu_milli"` // tenths of a percent of one core
}

type agentOverviewJSON struct {
	UpdatedAt   time.Time       `json:"updated_at"`
	Days        int             `json:"days"`
	Pending     int             `json:"pending"`
	Urgent      int             `json:"urgent"`
	Suggestions int             `json:"suggestions"` // open, from the weekly review
	Funnel      []stageJSON     `json:"funnel"`
	Channels    []channelJSON   `json:"channels"`
	Needs       []agentNeedJSON `json:"needs"`
	Spend       spendJSON       `json:"spend"`
	Flights     []flightJSON    `json:"flights"`
	StripDays   int             `json:"strip_days"`
}

// stageJSON is how many leads reached a stage within the period.
type stageJSON struct {
	Stage string `json:"stage"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type channelJSON struct {
	Channel   string `json:"channel"`
	Contacted int    `json:"contacted"`
	Replied   int    `json:"replied"`
	Positive  int    `json:"positive"`
	Status    string `json:"status"` // "ok", "stopped" or "off"
	Reason    string `json:"reason,omitempty"`
	// First contacts sent today against today's cap.
	FirstToday int `json:"first_today"`
	FirstCap   int `json:"first_cap"`
}

type agentNeedJSON struct {
	What   string `json:"what"`
	Note   string `json:"note"`
	Action string `json:"action"`
	Href   string `json:"href"`
}

type spendJSON struct {
	TodayMicros  int64 `json:"today_micros"`
	BudgetMicros int64 `json:"budget_micros"`
	PeriodMicros int64 `json:"period_micros"`
}

type flightJSON struct {
	LeadID int64      `json:"lead_id"`
	Name   string     `json:"name"`
	Steps  []markJSON `json:"steps"`
}

// markJSON is one mark on a sequence strip, on its day since the first step.
type markJSON struct {
	Day   int    `json:"day"`
	Kind  string `json:"kind"` // "sent", "planned", "reply" or "cancelled"
	Label string `json:"label"`
}
