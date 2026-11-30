// Package llm is the only way the bot calls a language model. Every call goes
// to the owner's provider, OpenRouter unless llm_base_url names another that
// speaks the same interface, with the model the owner set for its task. It is
// logged with its tokens and cost, and refused once the day's budget is spent.
//
// Prompts belong to the packages that use them; this package knows nothing
// about scoring or drafting.
package llm

import (
	"context"
	"errors"
)

// Task is the kind of work a call does. The owner picks a model per task:
// "score", "classify", "extract", "draft", "reply", "review" or "plan".
type Task string

// Request is one model call. System and User are never stored, because they
// may hold a lead's details; only the ids and versions are logged.
type Request struct {
	Task          Task
	PromptID      string
	PromptVersion int
	System, User  string
	JSON          bool // ask for a JSON object reply
	MaxTokens     int
	LeadID        int64
}

// Response is a model's reply. CostMicros is in millionths of a US dollar.
type Response struct {
	Text, Model               string
	InputTokens, OutputTokens int
	CostMicros                int64
}

// Client completes requests.
type Client interface {
	Complete(ctx context.Context, r Request) (Response, error)
}

var (
	// ErrBudgetExceeded is returned, without calling the model, once today's
	// spend has reached the daily budget.
	ErrBudgetExceeded = errors.New("llm: daily budget exceeded")
	// ErrEmptyReply is returned when the model replies with no text.
	ErrEmptyReply = errors.New("llm: empty reply")
	// ErrBadJSON is returned when a JSON object was asked for and the reply
	// is not one.
	ErrBadJSON = errors.New("llm: reply is not a JSON object")
)
