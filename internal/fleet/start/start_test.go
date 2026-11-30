package start_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/start"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestStartingPointsMatchThePRD(t *testing.T) {
	want := []struct {
		id    string
		title string
		goal  fleetclient.Goal
	}{
		{"freelancer", "Freelancer finding clients", "book_calls"},
		{"agency", "Agency filling its pipeline", "book_calls"},
		{"local", "Local service business", "book_calls"},
		{"product", "Promoting a product or app", "get_signups"},
		{"audience", "Growing an audience", "grow_audience"},
		{"nothing", "Start from nothing", ""},
	}

	all := start.All()

	if len(all) != len(want) {
		t.Fatalf("All() has %d starting points, want %d", len(all), len(want))
	}
	for i, w := range want {
		p := all[i]
		if p.ID != w.id || p.Title != w.title || p.Goal != w.goal {
			t.Errorf("starting point %d = %q %q %q, want %q %q %q", i+1, p.ID, p.Title, p.Goal, w.id, w.title, w.goal)
		}
		if p.Description == "" || p.BudgetMicros <= 0 || len(p.Questions) < 3 {
			t.Errorf("%s lacks a description, a daily budget or its questions: %+v", p.ID, p)
		}
	}
}

func TestFreelancerAsksInTheOwnersWords(t *testing.T) {
	p, err := start.Get("freelancer")
	if err != nil {
		t.Fatalf("Get(freelancer): %v", err)
	}
	want := []string{"What you do", "Who hires you", "Where they are", "Work you can show", "Never say"}
	if len(p.Questions) != len(want) {
		t.Fatalf("questions = %q, want %q", p.Questions, want)
	}
	for i := range want {
		if p.Questions[i] != want[i] {
			t.Errorf("question %d = %q, want %q", i+1, p.Questions[i], want[i])
		}
	}
}

func TestGetRefusesAnUnknownStartingPoint(t *testing.T) {
	if _, err := start.Get("dentist"); !errors.Is(err, start.ErrUnknown) {
		t.Errorf("Get(dentist) error = %v, want ErrUnknown", err)
	}
}

func TestAllReturnsACopy(t *testing.T) {
	start.All()[0].Questions[0] = "changed"
	if p, _ := start.Get("freelancer"); p.Questions[0] != "What you do" {
		t.Error("changing what All returned changed the starting points")
	}
}

func TestEveryStartingPointHasAHint(t *testing.T) {
	// From PRD-v2 §6.4's "Typical first channel".
	want := map[string]string{
		"freelancer": "Typical first channel: email to businesses with a visible need.",
		"agency":     "Typical first channel: email, then LinkedIn.",
		"local":      "Typical first channel: email to nearby businesses.",
		"product":    "Typical first channel: social posts and replies, some email.",
		"audience":   "Typical first channel: social posts and replies.",
		"nothing":    "Typical first channel: the owner chooses.",
	}
	for _, p := range start.All() {
		if p.Hint != want[p.ID] || strings.Contains(p.Hint, "\n") {
			t.Errorf("%s: hint = %q, want %q on one line", p.ID, p.Hint, want[p.ID])
		}
	}
}
