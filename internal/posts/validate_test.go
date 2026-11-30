package posts_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/posts"
)

func TestLimitReturnsEachNetworksLimit(t *testing.T) {
	tests := []struct {
		network string
		want    int
	}{
		{"bluesky", 300},
		{"mastodon", 500},
		{"linkedin", 3000},
		{"unknown", 0},
	}
	for _, tt := range tests {
		if got := posts.Limit(tt.network); got != tt.want {
			t.Errorf("Limit(%q) = %d, want %d", tt.network, got, tt.want)
		}
	}
}

func TestValidateRefusesMentionsPlaceholdersMarkupAndForeignLinks(t *testing.T) {
	networks := []string{"bluesky", "mastodon"}
	p := sampleProfile()

	tests := []struct {
		name string
		body string
		want string // fragment expected in the one returned problem; "" means clean
	}{
		{
			name: "clean post with booking and portfolio links and hashtag",
			body: "Faster pages keep visitors reading #webdev. See our work at https://work.example.net/clinic or book a call at https://cal.example.org/alex.",
			want: "",
		},
		{
			name: "empty body",
			body: "   \n\t ",
			want: "empty",
		},
		{
			name: "bluesky handle mention",
			body: "Great point by @alice.bsky.social on fast forms.",
			want: "@alice.bsky.social",
		},
		{
			name: "plain handle mention",
			body: "Thanks @alice for sharing this.",
			want: "@alice",
		},
		{
			name: "mastodon federated mention",
			body: "Shoutout to @alice@mastodon.example for the tip.",
			want: "@alice@mastodon.example",
		},
		{
			name: "bracket placeholder",
			body: "We helped [Client Name] speed up their site.",
			want: "[Client Name]",
		},
		{
			name: "brace placeholder",
			body: "New case study for {{industry}} teams.",
			want: "{{industry}}",
		},
		{
			name: "angle placeholder",
			body: "Check out <insert metric> from our latest build.",
			want: "<insert metric>",
		},
		{
			name: "HTML markup",
			body: "Ship <b>faster</b> pages this week.",
			want: "markup",
		},
		{
			name: "HTML anchor markup",
			body: `Book <a href="https://cal.example.org/alex">here</a>.`,
			want: "markup",
		},
		{
			name: "markdown bold markup",
			body: "Ship **faster** pages this week.",
			want: "markup",
		},
		{
			name: "markdown link markup",
			body: "Book [a call](https://cal.example.org/alex) this week.",
			want: "markup",
		},
		{
			name: "markdown heading markup",
			body: "# Weekly tip\nCompress your hero images.",
			want: "markup",
		},
		{
			name: "markdown inline code markup",
			body: "Check your `Cache-Control` header today.",
			want: "markup",
		},
		{
			name: "foreign full URL",
			body: "Read more at https://other.example.net/post.",
			want: "other.example.net",
		},
		{
			name: "foreign bare domain",
			body: "Compare speeds on other.example.net today.",
			want: "other.example.net",
		},
		{
			name: "parent of booking host is foreign",
			body: "Visit https://example.org for details.",
			want: "example.org",
		},
		{
			name: "non-link dotted terms allowed",
			body: "We rebuilt the site in Node.js v1.2 and cut load time to 0.8 seconds (e.g. smaller images).",
			want: "",
		},
		{
			name: "bare booking and portfolio domains allowed",
			body: "Work at work.example.net/clinic and booking at cal.example.org/alex.",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := posts.Validate(tt.body, networks, p)
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("Validate = %q, want no problems", got)
				}
				return
			}
			if len(got) == 0 {
				t.Fatalf("Validate = empty, want a problem mentioning %q", tt.want)
			}
			found := false
			for _, prob := range got {
				if strings.Contains(prob, tt.want) {
					found = true
				}
				if !strings.HasSuffix(prob, ".") {
					t.Errorf("problem %q is not a plain sentence ending with a period", prob)
				}
			}
			if !found {
				t.Errorf("Validate = %q, want a problem mentioning %q", got, tt.want)
			}
		})
	}
}

func TestValidateUsesTheShortestNetworkLimit(t *testing.T) {
	p := sampleProfile()
	body350 := strings.Repeat("a", 350)

	// 350 fits Mastodon (500) and LinkedIn (3000), but fails when Bluesky (300) is included.
	if got := posts.Validate(body350, []string{"mastodon", "linkedin"}, p); len(got) != 0 {
		t.Fatalf("Validate for mastodon+linkedin = %q, want no problems", got)
	}
	got := posts.Validate(body350, []string{"linkedin", "mastodon", "bluesky"}, p)
	if len(got) != 1 || !strings.Contains(got[0], "bluesky") || !strings.Contains(got[0], "300") {
		t.Fatalf("Validate for all three networks = %q, want one problem citing bluesky 300 limit", got)
	}

	// 600 fails Mastodon (500) when Bluesky is not targeted.
	body600 := strings.Repeat("a", 600)
	got = posts.Validate(body600, []string{"linkedin", "mastodon"}, p)
	if len(got) != 1 || !strings.Contains(got[0], "mastodon") || !strings.Contains(got[0], "500") {
		t.Fatalf("Validate for linkedin+mastodon = %q, want one problem citing mastodon 500 limit", got)
	}

	// 600 fits LinkedIn alone (3000), while 3001 fails LinkedIn.
	if got := posts.Validate(body600, []string{"linkedin"}, p); len(got) != 0 {
		t.Fatalf("Validate 600 chars for linkedin = %q, want no problems", got)
	}
	body3001 := strings.Repeat("a", 3001)
	got = posts.Validate(body3001, []string{"linkedin"}, p)
	if len(got) != 1 || !strings.Contains(got[0], "linkedin") || !strings.Contains(got[0], "3000") {
		t.Fatalf("Validate 3001 chars for linkedin = %q, want one problem citing linkedin 3000 limit", got)
	}
}

func TestValidateCountsBlueskyGraphemesAndBytes(t *testing.T) {
	p := sampleProfile()
	// Family ZWJ emoji is 7 runes / 25 UTF-8 bytes, but 1 grapheme cluster.
	zwj := "👨‍👩‍👧‍👦"
	body300 := strings.Repeat("a", 299) + zwj
	if got := posts.Validate(body300, []string{"bluesky"}, p); len(got) != 0 {
		t.Errorf("300 graphemes with ZWJ emoji = %q, want no problems", got)
	}
	body301 := strings.Repeat("a", 300) + zwj
	if got := posts.Validate(body301, []string{"bluesky"}, p); len(got) != 1 {
		t.Errorf("301 graphemes with ZWJ emoji = %q, want 1 problem", got)
	}
	// Combining diacritic: 'e' + U+0301 is 2 runes but 1 grapheme cluster.
	combined := strings.Repeat("e\u0301", 300)
	if got := posts.Validate(combined, []string{"bluesky"}, p); len(got) != 0 {
		t.Errorf("300 combining-mark graphemes = %q, want no problems", got)
	}
	// 300 graphemes that exceed Bluesky's 3,000 UTF-8 byte maxLength (200 * 25 = 5,000 bytes).
	heavyBytes := strings.Repeat(zwj, 200)
	if got := posts.Validate(heavyBytes, []string{"bluesky"}, p); len(got) != 1 || !strings.Contains(got[0], "bluesky") {
		t.Errorf("200 ZWJ emojis (5000 bytes) = %q, want bluesky byte limit problem", got)
	}
}

func TestValidateCountsMastodonURLsAs23Characters(t *testing.T) {
	p := sampleProfile()
	// 73-character allowed URL counts as 23 characters on Mastodon.
	longURL := "https://cal.example.org/alex/book-a-free-website-review-consultation-call"
	// 476 + 1 space + 23 = 500 graphemes on Mastodon (even though raw length is 550).
	fits := strings.Repeat("a", 476) + " " + longURL
	if got := posts.Validate(fits, []string{"mastodon"}, p); len(got) != 0 {
		t.Errorf("476 chars + long URL on Mastodon = %q, want no problems", got)
	}
	// 477 + 1 space + 23 = 501 graphemes on Mastodon -> over limit.
	tooLong := strings.Repeat("a", 477) + " " + longURL
	if got := posts.Validate(tooLong, []string{"mastodon"}, p); len(got) != 1 || !strings.Contains(got[0], "mastodon") {
		t.Errorf("477 chars + long URL on Mastodon = %q, want mastodon limit problem", got)
	}

	// Short URL (19 chars) STILL counts as 23 chars on Mastodon!
	shortProfile := sampleProfile()
	shortProfile.BookingURL = "https://a.example/b"
	// 477 + 1 space + 23 = 501 > 500 (even though raw length is 497).
	shortURLOver := strings.Repeat("a", 477) + " https://a.example/b"
	if got := posts.Validate(shortURLOver, []string{"mastodon"}, shortProfile); len(got) != 1 || !strings.Contains(got[0], "mastodon") {
		t.Errorf("477 chars + short URL on Mastodon = %q, want mastodon limit problem", got)
	}
}
