package settings

import (
	"context"
	"fmt"
	"slices"
)

// SocialNetworks returns the networks a bot can publish posts to
// (architecture-fleet §15.3).
func SocialNetworks() []string {
	return []string{"bluesky", "mastodon", "linkedin"}
}

// PublishNetworks returns the networks this bot publishes to; none unless the
// owner chose some.
func (s *Store) PublishNetworks(ctx context.Context) ([]string, error) {
	var ns []string
	err := s.Get(ctx, "publish_networks", &ns)
	return ns, err
}

// SetPublishNetworks stores the networks this bot publishes to. A network not
// in SocialNetworks, or one listed twice, is rejected before anything is
// saved.
func (s *Store) SetPublishNetworks(ctx context.Context, ns []string) error {
	for i, n := range ns {
		if !slices.Contains(SocialNetworks(), n) {
			return fmt.Errorf("unknown network %q: want bluesky, mastodon or linkedin", n)
		}
		if slices.Contains(ns[:i], n) {
			return fmt.Errorf("network %q is listed twice", n)
		}
	}
	return s.Set(ctx, "publish_networks", ns)
}

// PostsPerWeek returns how many posts the bot drafts for each week.
func (s *Store) PostsPerWeek(ctx context.Context) (int, error) {
	var n int
	err := s.Get(ctx, "posts_per_week", &n)
	return n, err
}

// SetPostsPerWeek stores how many posts the bot drafts for each week, from 0
// to 14.
func (s *Store) SetPostsPerWeek(ctx context.Context, n int) error {
	if n < 0 || n > 14 {
		return fmt.Errorf("posts per week %d: want 0 to 14", n)
	}
	return s.Set(ctx, "posts_per_week", n)
}

// defaultPostCap is a network's daily post cap when caps has no post pair for
// it (architecture-fleet §15.4), and 0 for any other channel.
func defaultPostCap(channel string) int {
	switch channel {
	case "bluesky", "mastodon":
		return 2
	case "linkedin":
		return 1
	}
	return 0
}
