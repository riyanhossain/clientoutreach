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
type Outbound struct {
	MessageID                              int64
	To, Subject, Body, InReplyTo, FromName string
	References                             []string
}

// Inbound is one message read from a channel. FromOwner marks a message the
// owner sent by hand in a thread the bot started; its Body is always empty.
type Inbound struct {
	ExternalID, From, To, Subject, Body, InReplyTo string
	References                                     []string
	ReceivedAt                                     time.Time
	Bounce, AutoReply, FromOwner                   bool
}

// ErrNotSent is wrapped by Send when the server definitely did not accept the
// message; any other error means the outcome is unknown.
var ErrNotSent = errors.New("not sent")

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
