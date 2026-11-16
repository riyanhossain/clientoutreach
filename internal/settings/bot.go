package settings

import (
	"context"
	"fmt"
	"slices"
)

// botGoals are the goals a bot can work towards (architecture-fleet §4.1).
// They are plain strings here because fleetclient, which names the Goal type,
// imports this package.
var botGoals = []string{"book_calls", "get_signups", "grow_audience"}

// BotName returns the name the owner gave this bot in the fleet, empty for a
// standalone instance.
func (s *Store) BotName(ctx context.Context) (string, error) {
	var name string
	err := s.Get(ctx, "bot_name", &name)
	return name, err
}

// BotGoal returns what this bot works towards: "book_calls" unless the fleet
// set another goal.
func (s *Store) BotGoal(ctx context.Context) (string, error) {
	var goal string
	err := s.Get(ctx, "bot_goal", &goal)
	return goal, err
}

// SetBot stores the bot's name and goal. A goal that is not one of the three
// is rejected before anything is saved.
func (s *Store) SetBot(ctx context.Context, name, goal string) error {
	if !slices.Contains(botGoals, goal) {
		return fmt.Errorf("unknown bot goal %q: want book_calls, get_signups or grow_audience", goal)
	}
	if err := s.Set(ctx, "bot_name", name); err != nil {
		return err
	}
	return s.Set(ctx, "bot_goal", goal)
}
