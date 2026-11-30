// Package start holds the starting points a new bot begins from
// (PRD-v2 §6.4): a short description of a common job that pre-fills the goal
// and the daily budget, and asks the brief's questions in the owner's words.
// A starting point is only a pre-filled form; the owner can change all of it.
package start

import (
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// ErrUnknown is returned by Get for an id that is not a starting point.
var ErrUnknown = errors.New("unknown starting point")

// Point is one starting point.
type Point struct {
	ID          string
	Title       string
	Description string
	// Goal is empty for "Start from nothing": the owner chooses.
	Goal fleetclient.Goal
	// BudgetMicros is the default daily model budget. The daily sending caps
	// are the bot's own guardrails and are not a starting point's to set.
	BudgetMicros int64
	// Questions are what the brief asks, in order; the first one must be answered.
	Questions []string
	// Hint is one line for the strategist: the typical first channel.
	Hint string
}

// All returns the starting points in the order the screens show them.
func All() []Point {
	return []Point{
		{ID: "freelancer", Title: "Freelancer finding clients", Description: "Designer, developer, writer, consultant",
			Goal: "book_calls", BudgetMicros: 1_000_000,
			Questions: []string{"What you do", "Who hires you", "Where they are", "Work you can show", "Never say"},
			Hint:      "Typical first channel: email to businesses with a visible need."},
		{ID: "agency", Title: "Agency filling its pipeline", Description: "A studio or team selling a service",
			Goal: "book_calls", BudgetMicros: 1_500_000,
			Questions: []string{"What your studio sells", "Which businesses buy it", "Where they are", "Clients and work you can name", "Never say"},
			Hint:      "Typical first channel: email, then LinkedIn."},
		{ID: "local", Title: "Local service business", Description: "Customers near you",
			Goal: "book_calls", BudgetMicros: 1_000_000,
			Questions: []string{"What you offer, and from what price", "Who your customers are", "How far you travel or deliver", "Reviews or results you can point to", "Never say"},
			Hint:      "Typical first channel: email to nearby businesses."},
		{ID: "product", Title: "Promoting a product or app", Description: "Signups, mostly through social channels",
			Goal: "get_signups", BudgetMicros: 1_000_000,
			Questions: []string{"What the product does", "Who it is for", "Where they spend time online", "Why someone should try it", "Never say"},
			Hint:      "Typical first channel: social posts and replies, some email."},
		{ID: "audience", Title: "Growing an audience", Description: "Posts and replies, no cold email",
			Goal: "grow_audience", BudgetMicros: 500_000,
			Questions: []string{"What you make or share", "Who you want to reach", "Where they spend time online", "Never say"},
			Hint:      "Typical first channel: social posts and replies."},
		{ID: "nothing", Title: "Start from nothing", Description: "Fill everything in yourself",
			BudgetMicros: 1_000_000,
			Questions:    []string{"What is being offered", "Who it is for, and where", "Proof you can point to", "Never say"},
			Hint:         "Typical first channel: the owner chooses."},
	}
}

// Get returns the starting point with id, or ErrUnknown.
func Get(id string) (Point, error) {
	for _, p := range All() {
		if p.ID == id {
			return p, nil
		}
	}
	return Point{}, fmt.Errorf("starting point %q: %w", id, ErrUnknown)
}
