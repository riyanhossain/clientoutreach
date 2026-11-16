package settings_test

import "testing"

func TestBotDefaultsToNoNameAndBookCalls(t *testing.T) {
	s := newStore(t)

	name, err := s.BotName(t.Context())
	if err != nil {
		t.Fatalf("BotName: %v", err)
	}
	goal, err := s.BotGoal(t.Context())
	if err != nil {
		t.Fatalf("BotGoal: %v", err)
	}
	if name != "" || goal != "book_calls" {
		t.Errorf("defaults = %q, %q; want \"\", \"book_calls\"", name, goal)
	}
}

func TestSetBotThenBotNameAndGoalRoundTrip(t *testing.T) {
	for _, goal := range []string{"book_calls", "get_signups", "grow_audience"} {
		t.Run(goal, func(t *testing.T) {
			s := newStore(t)
			if err := s.SetBot(t.Context(), "Dentists in Austin", goal); err != nil {
				t.Fatalf("SetBot: %v", err)
			}
			name, err := s.BotName(t.Context())
			if err != nil {
				t.Fatalf("BotName: %v", err)
			}
			got, err := s.BotGoal(t.Context())
			if err != nil {
				t.Fatalf("BotGoal: %v", err)
			}
			if name != "Dentists in Austin" || got != goal {
				t.Errorf("got %q, %q; want %q, %q", name, got, "Dentists in Austin", goal)
			}
		})
	}
}

func TestSetBotRejectsUnknownGoal(t *testing.T) {
	s := newStore(t)

	if err := s.SetBot(t.Context(), "Example bot", "sell_everything"); err == nil {
		t.Fatal("SetBot accepted an unknown goal")
	}
	if name, err := s.BotName(t.Context()); err != nil || name != "" {
		t.Errorf("BotName after a refused SetBot = %q, %v; want it unchanged", name, err)
	}
}
