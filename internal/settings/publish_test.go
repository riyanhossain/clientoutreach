package settings_test

import (
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestSocialNetworksAreBlueskyMastodonLinkedIn(t *testing.T) {
	want := []string{"bluesky", "mastodon", "linkedin"}
	if got := settings.SocialNetworks(); !slices.Equal(got, want) {
		t.Errorf("SocialNetworks() = %q, want %q", got, want)
	}
}

func TestSetPublishNetworksRefusesUnknownOrDuplicate(t *testing.T) {
	s := newStore(t)
	got, err := s.PublishNetworks(t.Context())
	if err != nil {
		t.Fatalf("PublishNetworks: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("PublishNetworks before any set = %q, want none", got)
	}

	want := []string{"mastodon", "bluesky"}
	if err := s.SetPublishNetworks(t.Context(), want); err != nil {
		t.Fatalf("SetPublishNetworks(%q): %v", want, err)
	}
	for _, bad := range [][]string{
		{"bluesky", "x"},
		{"Bluesky"},
		{"email"},
		{"mastodon", "linkedin", "mastodon"},
	} {
		if err := s.SetPublishNetworks(t.Context(), bad); err == nil {
			t.Errorf("SetPublishNetworks(%q) accepted, want an error", bad)
		}
	}

	got, err = s.PublishNetworks(t.Context())
	if err != nil {
		t.Fatalf("PublishNetworks: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("PublishNetworks after refused sets = %q, want %q", got, want)
	}
}

func TestPostsPerWeekDefaultsToThreeAndStaysInRange(t *testing.T) {
	s := newStore(t)
	if n, err := s.PostsPerWeek(t.Context()); err != nil || n != 3 {
		t.Fatalf("PostsPerWeek before any set = %d, %v; want 3", n, err)
	}

	for _, n := range []int{0, 14} {
		if err := s.SetPostsPerWeek(t.Context(), n); err != nil {
			t.Fatalf("SetPostsPerWeek(%d): %v", n, err)
		}
		if got, err := s.PostsPerWeek(t.Context()); err != nil || got != n {
			t.Errorf("PostsPerWeek after setting %d = %d, %v", n, got, err)
		}
	}
	for _, n := range []int{-1, 15} {
		if err := s.SetPostsPerWeek(t.Context(), n); err == nil {
			t.Errorf("SetPostsPerWeek(%d) accepted, want an error", n)
		}
	}
	if got, _ := s.PostsPerWeek(t.Context()); got != 14 {
		t.Errorf("PostsPerWeek after refused sets = %d, want 14", got)
	}
}

func TestPostCapFallsBackToNetworkDefault(t *testing.T) {
	s := newStore(t)
	capFor := func(channel, action string) int {
		t.Helper()
		n, err := s.CapFor(t.Context(), channel, action)
		if err != nil {
			t.Fatalf("CapFor(%s, %s): %v", channel, action, err)
		}
		return n
	}
	defaults := []struct {
		channel, action string
		want            int
	}{
		{"bluesky", "post", 2},
		{"mastodon", "post", 2},
		{"linkedin", "post", 1},
		{"email", "first_contact", 20},
		{"email", "follow_up", 40},
		{"email", "reply", 40},
		{"email", "post", 0},
		{"linkedin", "first_contact", 0},
	}
	for _, tt := range defaults {
		if got := capFor(tt.channel, tt.action); got != tt.want {
			t.Errorf("default CapFor(%s, %s) = %d, want %d", tt.channel, tt.action, got, tt.want)
		}
	}

	stored := []settings.Cap{
		{Channel: "email", Action: "first_contact", PerDay: 7},
		{Channel: "bluesky", Action: "post", PerDay: 5},
		{Channel: "linkedin", Action: "post", PerDay: 0},
	}
	if err := s.Set(t.Context(), "caps", stored); err != nil {
		t.Fatalf("Set caps: %v", err)
	}
	afterSet := []struct {
		channel, action string
		want            int
	}{
		{"bluesky", "post", 5},
		{"linkedin", "post", 0},
		{"mastodon", "post", 2},
		{"email", "first_contact", 7},
		{"email", "follow_up", 0},
	}
	for _, tt := range afterSet {
		if got := capFor(tt.channel, tt.action); got != tt.want {
			t.Errorf("stored CapFor(%s, %s) = %d, want %d", tt.channel, tt.action, got, tt.want)
		}
	}
}
