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
//
// An email from an own_server mailbox also names the owner's mail server by
// ServerIPv4, with the send's Action ("first_contact", "follow_up" or
// "reply") and the bot's local Day ("2006-01-02"), so the fleet can hold
// every bot to the one server's pause and ramp. ServerIPv4 is empty for any
// other send, and the server rules are then skipped.
//
// Channel names a browser network ("linkedin"), and To is then the person's
// handle there. "" or "email" is an email, as before.
type CheckRequest struct {
	Slot                      int
	To, Domain, Name, Country string
	ServerIPv4, Action, Day   string
	Channel                   string
}

// CheckResult is the fleet's answer to a check or a claim. Reason is "" when
// Allowed, else "suppressed", "held", "server_paused" or "server_cap", or, for
// a browser network, "account_stopped", "account_not_live" or "account_cap". When
// Reason is "held", HolderSlot names the holding bot and HeldUntil is when
// the hold lapses; HeldUntil is zero when the holder's lead replied, since
// that hold never lapses, and for every other answer.
type CheckResult struct {
	Allowed    bool
	Reason     string
	HolderSlot int
	HeldUntil  time.Time
}

// Claim tells the fleet that the bot in Slot wrote to Email, and to the
// business at Domain when it is not empty, at At, or that the lead replied.
//
// The claim for a confirmed own_server first contact also names the server
// by ServerIPv4, the bot's local Day of the send, and its MessageID, so the
// fleet counts the send toward the server-wide ramp once, however often the
// claim repeats. ServerIPv4 is empty for every other claim.
//
// A claim on a browser network names it by Channel and the person by Handle;
// Email may then be empty.
type Claim struct {
	Slot            int
	Email, Domain   string
	At              time.Time
	Replied         bool
	ServerIPv4, Day string
	MessageID       int64
	Channel, Handle string
}

// ServerPause reports, from the bot in Slot, that the owner's mail server at
// ServerIPv4 was refused or blocklisted (Reason "server_refused" or
// "blocklisted"), or, to resume it, that the owner resumed it.
type ServerPause struct {
	Slot               int
	ServerIPv4, Reason string
}

// Configure is what the fleet sets on an instance when a bot is created or
// edited. Brief is the owner's brief and StartHint the starting point's one
// line for the strategist; both are the owner's words, never logged.
type Configure struct {
	Name         string
	Goal         Goal
	Identity     settings.OwnerProfile
	BudgetMicros int64
	Countries    []string
	Brief        string
	StartHint    string
}

// SearchRequest asks the fleet to search the web for Query on behalf of the
// bot in Slot, for leads in Country.
type SearchRequest struct {
	Slot           int
	Query, Country string
}

// SearchHit is one result of a web search.
type SearchHit struct{ URL, Title, Snippet string }

// SearchResult is the fleet's answer to a search.
type SearchResult struct{ Hits []SearchHit }

// Summary is an instance's counts and money for the fleet's screens. It never
// carries a lead's name, an address or message text. Today.Posts counts the
// post targets handed over today and NeedsYou.Posts the post drafts waiting
// for the owner. SocialToday counts the browser actions sent today, and
// NeedsYou.Suggestions the open suggestions.
type Summary struct {
	Slot            int
	Name, Goal      string
	State           string // "running" | "paused"
	Version         string
	StartedAt       time.Time
	LastError       *SummaryError // nil when none in 24 hours
	Today           struct{ LeadsFound, EmailsSent, EmailCapacity, Replies, Positive, Posts int }
	SocialToday     struct{ Comments, Connects, Messages int }
	NeedsYou        struct{ Approvals, Urgent, Replies, Alerts, UnresolvedSends, SpotChecks, Posts, Suggestions int }
	TokensToday     struct{ In, Out int64 }
	CostTodayMicros int64
	BudgetMicros    int64
	Cost30dMicros   int64
	Positive30d     int
	LeadSupply      struct{ QualifiedWaiting, CapacityTomorrow int }
	Senders         struct{ Healthy, Ramping, Paused int } // mailboxes; one not yet Ready is none of these
	Setup           struct{ Model, Sender bool }           // which connections this bot has
	Strategy        struct {
		Approved bool
		Waiting  int // proposed versions the owner hasn't decided
	}
}

// SummaryError is the latest error an instance hit.
type SummaryError struct {
	At   time.Time
	Text string
}

// Lease is a bot's turn in its browser environment (architecture-fleet
// §16.4). A request carries Slot, the answer adds ID and ExpiresAt, and a
// release carries Slot and ID.
type Lease struct {
	Slot      int
	ID        string
	ExpiresAt time.Time
}

// Act asks the fleet to take one Action ("comment", "connect" or "message")
// on Network for the bot in Slot, under its lease LeaseID, toward the person
// Handle. Target is the post's address for a comment and the handle
// otherwise. MessageID is the bot's message, so the fleet acts on it once.
type Act struct {
	Slot                                           int
	LeaseID, Network, Action, Handle, Target, Text string
	MessageID                                      int64
}

// ActResult is the network's id for what an Act sent.
type ActResult struct{ ExternalID string }

// Read asks the fleet to read Network for the bot in Slot, under its lease
// LeaseID. Kind "search" finds public posts that match Query; Kind "inbox"
// reads what came in since Since.
type Read struct {
	Slot                          int
	LeaseID, Network, Kind, Query string
	Since                         time.Time
}

// ReadItem is one thing a read found. Kind is "post", "comment_reply",
// "connection_accepted" or "message". InReplyTo names what it answers, and
// FromSelf marks one written by the account itself.
type ReadItem struct {
	Kind                                                       string
	URL, AuthorName, AuthorHandle, Text, ExternalID, InReplyTo string
	At                                                         time.Time
	FromSelf                                                   bool
}

// Account is one network signed in within the bot's environment: its State
// ("signed_out", "read_only", "live" or "stopped") and, once stopped, the
// Reason. Shared says another bot uses the environment too, never which.
type Account struct {
	Network, State, Reason string
	Shared                 bool
}

// Refusal is the body of every 409 under /api/v1/browser/. Reason says why
// nothing was done. For "lease_held", HolderSlot is the environment's holder
// (0: the owner) and RetryAt when to ask again.
type Refusal struct {
	Reason     string
	HolderSlot int
	RetryAt    time.Time
}

// Error names the refusal's reason.
func (r *Refusal) Error() string { return "fleet refused: " + r.Reason }
