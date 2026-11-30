package settings

import "context"

// BotBrief returns the brief this bot works from, in the owner's words, or
// "" when it has none.
func (s *Store) BotBrief(ctx context.Context) (string, error) {
	var brief string
	err := s.Get(ctx, "bot_brief", &brief)
	return brief, err
}

// SetBotBrief stores the brief this bot works from.
func (s *Store) SetBotBrief(ctx context.Context, brief string) error {
	return s.Set(ctx, "bot_brief", brief)
}

// BotStartHint returns the starting point's one line for the strategist,
// which only the fleet's configure call sets, or "" when there is none.
func (s *Store) BotStartHint(ctx context.Context) (string, error) {
	var hint string
	err := s.Get(ctx, "bot_start_hint", &hint)
	return hint, err
}
