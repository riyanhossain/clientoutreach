// Package channel defines what every way of reaching people implements, so
// sequencing and the inbox work the same way whichever channel a lead is on.
package channel

import (
	"context"
	"errors"
	"time"
)

// Health is a channel's own report on whether it can work right now.
type Health struct {
	Status      string // "ok" | "stopped" | "disabled"
	Reason      string
	LastSuccess time.Time
}

// Outbound is one message to send. FromName is the owner's name as the
// profile has it at send time; when it is empty the channel uses its own.
// MailboxID is the mailbox it goes out from.
//
// On a browser network, Action is "comment", "connect" or "message", Handle
// is the person's handle there, and To is the action's target: the post's
// address for a comment, the handle otherwise. Both are empty for email.
type Outbound struct {
	MessageID, MailboxID                   int64
	To, Subject, Body, InReplyTo, FromName string
	References                             []string
	Action, Handle                         string
}

// Inbound is one message read from a channel. FromOwner marks a message the
// owner sent by hand in a thread the bot started; its Body is always empty.
// MailboxID is the mailbox it arrived at. Refused marks a bounce whose report
// says the receiving server turned the message away as spam, by policy or for
// a blocklist; RefusedIPs are the IPv4 addresses that refusal names.
//
// On a browser network, Signal is "" for a message, or what else was read:
// "comment_reply" or "connection_accepted". It is always "" for email.
type Inbound struct {
	MailboxID                                      int64
	ExternalID, From, To, Subject, Body, InReplyTo string
	References, RefusedIPs                         []string
	ReceivedAt                                     time.Time
	Bounce, AutoReply, FromOwner, Refused          bool
	Signal                                         string
}

// ErrNotSent is wrapped by Send when the server definitely did not accept the
// message; any other error means the outcome is unknown.
var ErrNotSent = errors.New("not sent")

// Send wraps one of these, with ErrNotSent, to say why an email was not
// sent, so the sender knows whether to blame the message, the mailbox or the
// network:
//   - ErrRecipientRefused: the server refused the recipient for good, a 5xx
//     answer to RCPT. It is a bounce. A 4xx answer to RCPT, a refusal for
//     now, wraps none of the three.
//   - ErrSenderRefused: the server refused the sender, any answer but 250 to
//     MAIL FROM, or a 5xx answer to a step before it (the greeting, EHLO or
//     STARTTLS), as over a daily limit.
//   - ErrUnreachable: the server was not reached. DNS, the connection or TLS
//     failed, the server stopped answering before DATA, or it answered a step
//     before MAIL FROM with a 4xx, as 421 "service not available" does.
var (
	ErrRecipientRefused = errors.New("recipient refused")
	ErrSenderRefused    = errors.New("sender refused")
	ErrUnreachable      = errors.New("server unreachable")
)

// Channel is the part every channel shares.
type Channel interface {
	Name() string
	Health(ctx context.Context) Health
}

// Sender is a channel that can deliver a message.
type Sender interface {
	Channel
	Send(ctx context.Context, o Outbound) (externalID string, err error)
}

// Fetcher is a channel that can read new messages.
type Fetcher interface {
	Channel
	Fetch(ctx context.Context, since time.Time) ([]Inbound, error)
}

// Post is one post to publish on a network.
type Post struct {
	PostTargetID int64
	Body         string
}

// PostOutcome is what a publisher reports about a post it was handed: Status
// is "pending", "published" (URL is the post on the network) or "failed"
// (Error is the publisher's reason).
type PostOutcome struct {
	Status, URL, Error string
	At                 time.Time
}

// Publisher is a channel that publishes posts to one network. Name is the
// network: "bluesky", "mastodon" or "linkedin".
type Publisher interface {
	Channel
	// Publish wraps ErrNotSent when the publisher definitely refused the
	// post; any other error means the outcome is unknown.
	Publish(ctx context.Context, p Post) (externalID string, err error)
	Outcome(ctx context.Context, externalID string) (PostOutcome, error)
}
