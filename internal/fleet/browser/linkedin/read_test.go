package linkedin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const threadAddr = "https://www.linkedin.com/messaging/thread/2-YW5hLXRocmVhZA==/"

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// sameItems compares items field by field, and their times as instants.
func sameItems(got, want []fleetclient.ReadItem) bool {
	return slices.EqualFunc(got, want, func(a, b fleetclient.ReadItem) bool {
		same := a.At.Equal(b.At)
		a.At, b.At = time.Time{}, time.Time{}
		return same && a == b
	})
}

func TestSearchReadsPosts(t *testing.T) {
	f := newFixture(t, map[string]string{searchURL + "?keywords=website+redesign": page(t, "search.html")})
	got, err := f.n.Read(context.Background(), f.p, fleetclient.Read{Kind: "search", Query: "website redesign"})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	want := []fleetclient.ReadItem{
		{
			Kind: "post", URL: postAddr, AuthorName: "Ana Example", AuthorHandle: anaHandle,
			Text:       "We are looking for a designer for our new site. Any recommendations?",
			ExternalID: postURN, At: at("2026-11-29T09:30:00Z"),
		},
		{
			Kind: "post", URL: "https://www.linkedin.com/feed/update/urn:li:ugcPost:7400000000000000003/",
			AuthorName: "Ben Example", AuthorHandle: "in/ben-example-0a1b2c",
			Text:       "Who has redesigned a shop's site recently?",
			ExternalID: "urn:li:ugcPost:7400000000000000003", At: at("2026-11-30T07:15:00Z"),
		},
	}
	if !sameItems(got, want) {
		t.Errorf("Read =\n%+v\nwant (a company's post left out)\n%+v", got, want)
	}
}

func TestSearchReturnsAtMostTwentyPosts(t *testing.T) {
	var posts strings.Builder
	for i := range 25 {
		fmt.Fprintf(&posts, `<div class="feed-shared-update-v2" data-urn="urn:li:activity:74000000000000001%02d">
<a class="update-components-actor__meta-link" href="/in/person-%d/"><span class="update-components-actor__title">Person %d</span></a>
<time datetime="2026-11-30T07:00:00Z">5h</time><div class="update-components-text">Post %d</div></div>`, i, i, i, i)
	}
	html := `<html><body><div class="search-results-container">` + posts.String() + `</div></body></html>`
	f := newFixture(t, map[string]string{searchURL + "?keywords=design": html})
	got, err := f.n.Read(context.Background(), f.p, fleetclient.Read{Kind: "search", Query: "design"})
	if err != nil || len(got) != 20 {
		t.Fatalf("Read = %d items, %v; want 20", len(got), err)
	}
}

// readInbox reads the saved inbox since the start of 2026-11-30.
func readInbox(t *testing.T) []fleetclient.ReadItem {
	t.Helper()
	f := newFixture(t, map[string]string{
		notificationsURL: page(t, "notifications.html"),
		messagingURL:     page(t, "messaging.html"),
		threadAddr:       page(t, "thread.html"),
	})
	items, err := f.n.Read(context.Background(), f.p, fleetclient.Read{Kind: "inbox", Since: at("2026-11-30T00:00:00Z")})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return items
}

func TestInboxReadsSinceAndMarksTheAccountsOwnMessages(t *testing.T) {
	want := []fleetclient.ReadItem{
		{
			Kind: "connection_accepted", URL: "https://www.linkedin.com/in/cy-example/",
			AuthorName: "Cy Example", AuthorHandle: "in/cy-example",
			ExternalID: "urn:li:fsd_notificationCard:(INVITATION_ACCEPTED,urn:li:fsd_profile:ACoAA0003)",
			At:         at("2026-11-30T09:00:00Z"),
		},
		{
			Kind: "message", URL: threadAddr, AuthorName: "Ana Example", AuthorHandle: anaHandle,
			Text:       "Could you share a few examples of your work?",
			ExternalID: "urn:li:msg_message:(urn:li:fsd_profile:ACoAA0001,2-MTAy)", At: at("2026-11-30T09:30:00Z"),
		},
		{
			Kind: "comment_reply", URL: postAddr, AuthorName: "Ana Example", AuthorHandle: anaHandle,
			Text:       "Thanks, happy to talk about it.",
			ExternalID: "urn:li:comment:(activity:7400000000000000001,7400000000000000101)",
			InReplyTo:  postURN, At: at("2026-11-30T09:45:00Z"),
		},
		{
			Kind: "message", URL: threadAddr, AuthorName: "Ana Example", AuthorHandle: anaHandle,
			Text: "Of course, here are three.", ExternalID: sentURN, At: at("2026-11-30T10:00:00Z"), FromSelf: true,
		},
	}
	// Older items, a reaction, and the older conversation (never opened:
	// no page is saved for it) are left out; items come oldest first.
	if got := readInbox(t); !sameItems(got, want) {
		t.Errorf("Read =\n%+v\nwant\n%+v", got, want)
	}
}

func TestIDThatWouldEndTheSelectorIsPageChanged(t *testing.T) {
	thread := strings.Replace(page(t, "thread.html"), `2-MTAy)"`, `2-MT&quot;Ay)"`, 1)
	f := newFixture(t, map[string]string{
		notificationsURL: page(t, "notifications.html"),
		messagingURL:     page(t, "messaging.html"),
		threadAddr:       thread,
	})
	_, err := f.n.Read(context.Background(), f.p, fleetclient.Read{Kind: "inbox"})
	if !isStop(err, "page_changed") {
		t.Errorf("Read err = %v, want page_changed", err)
	}
}

func TestUnknownReadIsRefused(t *testing.T) {
	f := newFixture(t, nil)
	if _, err := f.n.Read(context.Background(), f.p, fleetclient.Read{Kind: "profile"}); err == nil || len(f.d.Calls()) != 1 {
		t.Errorf("err = %v, calls %v; want refused before loading", err, f.d.Calls())
	}
}
