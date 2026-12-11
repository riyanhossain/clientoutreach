package api

import "time"

// The JSON the Browsers screens read. No view key is ever part of it.

type environmentsJSON struct {
	UpdatedAt    time.Time     `json:"updated_at"`
	Max          int           `json:"max"` // places for environments
	Environments []envJSON     `json:"environments"`
	Agents       []envUserJSON `json:"agents"` // every agent, oldest first
}

// envUserJSON is the environment an agent uses; EnvSlot 0 is none.
type envUserJSON struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	EnvSlot int    `json:"env_slot"`
}

type envDetailJSON struct {
	UpdatedAt   time.Time     `json:"updated_at"`
	Environment envJSON       `json:"environment"`
	AddNetworks []networkJSON `json:"add_networks"` // the networks it has no account on yet
}

type networkJSON struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

type createdEnvJSON struct {
	Slot    int  `json:"slot"`
	Started bool `json:"started"` // false: saved, but its browser did not start
}

type envJSON struct {
	Slot    int            `json:"slot"`
	Name    string         `json:"name"`
	Running bool           `json:"running"`
	Sample  *envSampleJSON `json:"sample"` // the latest reading today; null when stopped or none yet
	RxBytes int64          `json:"rx_bytes"`
	TxBytes int64          `json:"tx_bytes"`
	Agents  []envAgentJSON `json:"agents"` // the agents that use it
	Turn    *envTurnJSON   `json:"turn"`   // null when free
	// Accounts are in network order.
	Accounts []envAccountJSON `json:"accounts"`
}

type envSampleJSON struct {
	At       time.Time `json:"at"`
	MemBytes int64     `json:"mem_bytes"`
	CPUMilli int       `json:"cpu_milli"` // tenths of a percent of one core
}

// envAgentJSON is an agent that uses the environment, and its browser
// actions today, which count against the environment's shared caps.
type envAgentJSON struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Comments int    `json:"comments"`
	Connects int    `json:"connects"`
	Messages int    `json:"messages"`
}

// envTurnJSON is who holds the browser now: the owner in the remote view, or
// an agent for one operation.
type envTurnJSON struct {
	Owner     bool   `json:"owner"`
	AgentID   string `json:"agent_id,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
}

type envAccountJSON struct {
	Network string `json:"network"`
	Label   string `json:"label"`
	// State is "signed_out", "read_only", "live" or "stopped"; StopReason
	// is the last stop's: "login", "verification", "warning" or "page_changed".
	State           string         `json:"state"`
	StopReason      string         `json:"stop_reason"`
	TermsAcceptedAt *time.Time     `json:"terms_accepted_at"`
	SignedInAt      *time.Time     `json:"signed_in_at"`
	LiveAt          *time.Time     `json:"live_at"`
	StoppedAt       *time.Time     `json:"stopped_at"`
	RampDay         int            `json:"ramp_day"` // while live; 1 is the day it went live
	RampDays        int            `json:"ramp_days"`
	Caps            envActionsJSON `json:"caps"` // today's, while live
	FullCaps        envActionsJSON `json:"full_caps"`
	ReadLimits      envReadsJSON   `json:"read_limits"` // a day
}

type envActionsJSON struct {
	Comment int `json:"comment"`
	Connect int `json:"connect"`
	Message int `json:"message"`
}

type envReadsJSON struct {
	Search int `json:"search"`
	Inbox  int `json:"inbox"`
}
