// Package fleetclient is how a bot instance calls the fleet service, and the
// JSON shapes both sides share (architecture-fleet §4.1, §6 and §7). It is the
// only package that both an instance and the fleet import.
package fleetclient

import (
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// Goal is what a bot works towards: "book_calls", "get_signups" or
// "grow_audience".
type Goal string

// Suppression is one entry for the fleet's shared do-not-contact list, sent by
// the bot in Slot. Kind is "email" or "domain".
type Suppression struct {
	Slot                int
	Kind, Value, Reason string
}

// CheckRequest asks whether the bot in Slot may write to the address To.
// Domain is the lead's website domain, and may be empty. Name is accepted and
// ignored: the fleet never stores a lead's name.
type CheckRequest struct {
	Slot                      int
	To, Domain, Name, Country string
}

// CheckResult is the fleet's answer to a check or a claim. Reason is "" when
// Allowed, else "suppressed" or "held". When Reason is "held", HolderSlot
// names the holding bot and HeldUntil is when the hold lapses; HeldUntil is
// zero when the holder's lead replied, since that hold never lapses, and for
// every other answer.
type CheckResult struct {
	Allowed    bool
	Reason     string
	HolderSlot int
	HeldUntil  time.Time
}

// Claim tells the fleet that the bot in Slot wrote to Email, and to the
// business at Domain when it is not empty, at At, or that the lead replied.
type Claim struct {
	Slot          int
	Email, Domain string
	At            time.Time
	Replied       bool
}

// Configure is what the fleet sets on an instance when a bot is created or
// edited.
type Configure struct {
	Name         string
	Goal         Goal
	Identity     settings.OwnerProfile
	BudgetMicros int64
	Countries    []string
}

// Summary is an instance's counts and money for the fleet's screens. It never
// carries a lead's name, an address or message text.
type Summary struct {
	Slot            int
	Name, Goal      string
	State           string // "running" | "paused"
	Version         string
	StartedAt       time.Time
	LastError       *SummaryError // nil when none in 24 hours
	Today           struct{ LeadsFound, EmailsSent, EmailCapacity, Replies, Positive int }
	NeedsYou        struct{ Approvals, Urgent, Replies, Alerts, UnresolvedSends, SpotChecks int }
	TokensToday     struct{ In, Out int64 }
	CostTodayMicros int64
	BudgetMicros    int64
	Cost30dMicros   int64
	Positive30d     int
	LeadSupply      struct{ QualifiedWaiting, CapacityTomorrow int }
	Senders         struct{ Healthy, Ramping, Paused int } // mailboxes; one not yet Ready is none of these
	Setup           struct{ Model, Sender bool }           // which connections this bot has
}

// SummaryError is the latest error an instance hit.
type SummaryError struct {
	At   time.Time
	Text string
}
