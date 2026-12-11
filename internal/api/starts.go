package api

import (
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/fleet/start"
)

// startJSON is one starting point: it fills in the goal and the daily
// budget and asks the brief's questions, the first of which must be answered.
type startJSON struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Goal         string   `json:"goal"` // "" for "Start from nothing": the owner chooses
	BudgetMicros int64    `json:"budget_micros"`
	Questions    []string `json:"questions"`
	Hint         string   `json:"hint"`
}

// listStarts answers the starting points in the order the screens show them.
func (s *server) listStarts(w http.ResponseWriter, _ *http.Request) {
	var out []startJSON
	for _, p := range start.All() {
		out = append(out, startJSON{ID: p.ID, Title: p.Title, Description: p.Description, Goal: string(p.Goal),
			BudgetMicros: p.BudgetMicros, Questions: p.Questions, Hint: p.Hint})
	}
	writeJSON(w, http.StatusOK, struct {
		Starts []startJSON `json:"starts"`
	}{out})
}
