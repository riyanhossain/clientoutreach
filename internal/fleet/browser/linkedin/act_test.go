package linkedin

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/browsertest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// sentURN is the message the account sends in these tests; thread.html shows
// it as the account's own.
const sentURN = "urn:li:msg_message:(urn:li:fsd_profile:ACoAA0001,2-MTAz)"

const sentEvent = `<li><div class="msg-s-event-listitem" data-event-urn="` + sentURN + `">
<time datetime="2026-11-30T10:00:00Z">10:00 AM</time><p class="msg-s-event-listitem__body">Of course, here are three.</p></div></li>`

// sentPage shows after once css is clicked, as a page does when a send goes
// through.
type sentPage struct {
	browser.Page
	after   browser.Page
	css     string
	clicked bool
}

func (s *sentPage) Click(ctx context.Context, css string) error {
	err := s.Page.Click(ctx, css)
	s.clicked = s.clicked || css == s.css
	return err
}

func (s *sentPage) Find(ctx context.Context, css string) ([]browser.Node, error) {
	if s.clicked {
		return s.after.Find(ctx, css)
	}
	return s.Page.Find(ctx, css)
}

// sendingProfile is the profile tab, which shows the sent message once the
// message is sent.
func sendingProfile(t *testing.T, f *fixture) browser.Page {
	t.Helper()
	ctx := context.Background()
	list := `<ul class="msg-s-message-list-content">`
	after := strings.Replace(page(t, "profile.html"), list, list+sentEvent, 1)
	p, closeTab, err := browsertest.NewDialer(map[string]string{profileAddr: after}).Open(ctx, 1, f.n.Hosts())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeTab)
	if err := p.Go(ctx, profileAddr); err != nil {
		t.Fatal(err)
	}
	return &sentPage{Page: f.p, after: p, css: messageSend}
}

// anaAuthor is post.html's author link.
const anaAuthor = `<a class="update-components-actor__meta-link" href="/in/ana-example/">`

func TestCommentOnTheCheckedPersonsPostGoesOut(t *testing.T) {
	// The fleet checks Handle in lower case, so the author is matched in that form.
	for _, h := range []string{anaHandle, "In/Ana-Example"} {
		f := newFixture(t, map[string]string{postAddr: page(t, "post.html")})
		id, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "comment", Target: postAddr, Handle: h, Text: "Happy to help with the site."})
		if err != nil || id != postURN {
			t.Fatalf("Handle %q: Act = %q, %v; want the post's urn", h, id, err)
		}
		want := []browsertest.Call{
			{Op: "Type", Arg: commentBox, Text: "Happy to help with the site."},
			{Op: "Click", Arg: commentSubmit},
		}
		if got := f.sent(); !slices.Equal(got, want) {
			t.Errorf("Handle %q: sent %v, want %v", h, got, want)
		}
	}
}

func TestCommentRefusedWhenPostIsNotTheCheckedPersons(t *testing.T) {
	post := page(t, "post.html")
	benAuthor := strings.Replace(anaAuthor, "ana-example", "ben-example", 1)
	bens := strings.Replace(post, anaAuthor, benAuthor, 1)
	for _, tc := range []struct{ name, html, handle string }{
		{"another person's post", bens, anaHandle},
		{"a company's post", strings.Replace(post, anaAuthor, strings.Replace(anaAuthor, "in/ana-example", "company/example", 1), 1), anaHandle},
		{"the person's post beside it", strings.Replace(bens, `<main class="scaffold-layout__main">`,
			`<main class="scaffold-layout__main"><div class="feed-shared-update-v2" data-urn="urn:li:activity:7400000000000000002">`+anaAuthor+`Ana Example</a></div>`, 1), anaHandle},
		{"a post quoting the person's", strings.Replace(bens, `<div class="update-components-text">`,
			`<div class="update-components-mini-update-v2">`+anaAuthor+`Ana Example</a></div><div class="update-components-text">`, 1), anaHandle},
		// An author off LinkedIn has no handle, which an empty one must not match.
		{"an author off LinkedIn, and no handle", strings.Replace(post, anaAuthor, strings.Replace(anaAuthor, `"/in/`, `"https://www.example.com/in/`, 1), 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, map[string]string{postAddr: tc.html})
			_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "comment", Target: postAddr, Handle: tc.handle, Text: "Happy to help with the site."})
			var stop *browser.StopError
			if !errors.Is(err, browser.ErrNotSent) || errors.As(err, &stop) {
				t.Fatalf("Act err = %v, want not sent without a stop", err)
			}
			if got := f.sent(); len(got) != 0 {
				t.Errorf("clicked or typed %v", got)
			}
		})
	}
}

func TestCommentWithoutAuthorIsPageChanged(t *testing.T) {
	html := strings.Replace(page(t, "post.html"), anaAuthor, `<a href="/in/ana-example/">`, 1)
	f := newFixture(t, map[string]string{postAddr: html})
	_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "comment", Target: postAddr, Handle: anaHandle, Text: "Happy to help with the site."})
	if !errors.Is(err, browser.ErrNotSent) || !isStop(err, "page_changed") {
		t.Fatalf("Act err = %v, want not sent and page_changed", err)
	}
	if got := f.sent(); len(got) != 0 {
		t.Errorf("clicked or typed %v", got)
	}
	if len(f.waits) != tries-1 {
		t.Errorf("waited %d times, want %d between %d tries", len(f.waits), tries-1, tries)
	}
}

func TestConnectAddsTheNote(t *testing.T) {
	f := newFixture(t, map[string]string{profileAddr: page(t, "profile.html")})
	id, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "connect", Target: anaHandle, Text: "Enjoyed your post on the new site."})
	if err != nil || id != "" {
		t.Fatalf("Act = %q, %v; want no id and no error", id, err)
	}
	want := []browsertest.Call{
		{Op: "Click", Arg: connectButton},
		{Op: "Click", Arg: addNoteButton},
		{Op: "Type", Arg: noteBox, Text: "Enjoyed your post on the new site."},
		{Op: "Click", Arg: sendInvitation},
	}
	if got := f.sent(); !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}

func TestConnectWithNoNotesLeftIsNotSentAndDoesNotStop(t *testing.T) {
	upsell := strings.Replace(page(t, "profile.html"),
		`<textarea id="custom-message" name="message" maxlength="200"></textarea>`,
		`<div class="modal-upsell"><h2>Personalize every invitation with Premium</h2></div>`, 1)
	f := newFixture(t, map[string]string{profileAddr: upsell})
	_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "connect", Target: anaHandle, Text: "Hello Ana."})
	var stop *browser.StopError
	if !errors.Is(err, browser.ErrNotSent) || errors.As(err, &stop) {
		t.Fatalf("Act err = %v, want not sent without a stop", err)
	}
	for _, c := range f.sent() {
		if c.Op == "Type" || c.Arg == sendInvitation {
			t.Errorf("sent %v with no note box", c)
		}
	}
}

func TestMessageSends(t *testing.T) {
	f := newFixture(t, map[string]string{profileAddr: page(t, "profile.html")})
	id, err := f.n.Act(context.Background(), sendingProfile(t, f), fleetclient.Act{Action: "message", Target: anaHandle, Text: "Of course, here are three."})
	if err != nil || id != sentURN {
		t.Fatalf("Act = %q, %v; want the sent message's urn", id, err)
	}
	want := []browsertest.Call{
		{Op: "Click", Arg: messageButton},
		{Op: "Type", Arg: messageBox, Text: "Of course, here are three."},
		{Op: "Click", Arg: messageSend},
	}
	if got := f.sent(); !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}

func TestSentMessagesIDIsTheOneTheInboxReads(t *testing.T) {
	f := newFixture(t, map[string]string{profileAddr: page(t, "profile.html")})
	id, err := f.n.Act(context.Background(), sendingProfile(t, f), fleetclient.Act{Action: "message", Target: anaHandle, Text: "Of course, here are three."})
	if err != nil {
		t.Fatalf("Act: %v", err)
	}
	items := readInbox(t)
	if !slices.ContainsFunc(items, func(it fleetclient.ReadItem) bool { return it.FromSelf && it.ExternalID == id }) {
		t.Errorf("no message of the account's own with id %q in %v", id, items)
	}
}

func TestSentMessageWhoseIDNeverShowsIsAnUnknownOutcome(t *testing.T) {
	f := newFixture(t, map[string]string{profileAddr: page(t, "profile.html")})
	_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "message", Target: anaHandle, Text: "Hello Ana."})
	var stop *browser.StopError
	if err == nil || errors.Is(err, browser.ErrNotSent) || errors.As(err, &stop) {
		t.Fatalf("Act err = %v, want an error that is neither not-sent nor a stop", err)
	}
	if got := f.sent(); got[len(got)-1].Arg != messageSend {
		t.Errorf("sent %v, want the send clicked", got)
	}
}

func TestMessageBoxNotOnlyThePersonsIsPageChanged(t *testing.T) {
	profile := page(t, "profile.html")
	for name, html := range map[string]string{
		"another person's conversation": strings.Replace(profile, `<a href="/in/ana-example/">`, `<a href="/in/ben-example-0a1b2c/">`, 1),
		"two conversations open": strings.Replace(profile, `<form class="msg-form">`,
			`<form class="msg-form"><div class="msg-form__contenteditable" contenteditable="true"></div></form><form class="msg-form">`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, map[string]string{profileAddr: html})
			_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "message", Target: anaHandle, Text: "Hello Ana."})
			if !errors.Is(err, browser.ErrNotSent) || !isStop(err, "page_changed") {
				t.Fatalf("Act err = %v, want not sent and page_changed", err)
			}
			if got := f.sent(); !slices.Equal(got, []browsertest.Call{{Op: "Click", Arg: messageButton}}) {
				t.Errorf("sent %v, want only the Message button", got)
			}
		})
	}
}

func TestTargetOffLinkedInIsRefused(t *testing.T) {
	for _, a := range []fleetclient.Act{
		{Action: "comment", Target: "https://www.example.com/feed/update/urn:li:activity:7400000000000000001/"},
		{Action: "comment", Target: "https://www.linkedin.com.example.com/feed/update/urn:li:activity:7400000000000000001/"},
		{Action: "comment", Target: "https://www.linkedin.com:8443/feed/update/urn:li:activity:7400000000000000001/"},
		{Action: "comment", Target: "http://www.linkedin.com/feed/update/urn:li:activity:7400000000000000001/"},
		{Action: "comment", Target: "https://www.linkedin.com/in/ana-example/"},
		{Action: "comment", Target: ""},
		{Action: "connect", Target: "https://www.example.com/in/ana-example"},
		{Action: "connect", Target: "in/ana-example/../../logout"},
		{Action: "message", Target: "in/ana-example?x=1"},
		{Action: "message", Target: "ana-example"},
	} {
		a.Text = "Hello."
		f := newFixture(t, nil)
		_, err := f.n.Act(context.Background(), f.p, a)
		if !errors.Is(err, browser.ErrNotSent) {
			t.Errorf("%s %q: err = %v, want not sent", a.Action, a.Target, err)
		}
		if calls := f.d.Calls(); len(calls) != 1 {
			t.Errorf("%s %q: calls %v, want nothing after Open", a.Action, a.Target, calls)
		}
	}
}

func TestTextOverTheLimitIsRefused(t *testing.T) {
	pages := map[string]string{postAddr: page(t, "post.html"), profileAddr: page(t, "profile.html")}
	for _, tc := range []struct {
		action, target, text string
		sent                 bool
	}{
		{"comment", postAddr, strings.Repeat("a", 1250), true},
		{"comment", postAddr, strings.Repeat("a", 1251), false},
		{"connect", anaHandle, strings.Repeat("a", 200), true},
		{"connect", anaHandle, strings.Repeat("a", 201), false},
		{"connect", anaHandle, strings.Repeat("😀", 101), false}, // 202 UTF-16 units
	} {
		f := newFixture(t, pages)
		_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: tc.action, Target: tc.target, Handle: anaHandle, Text: tc.text})
		if tc.sent && err != nil {
			t.Errorf("%s of %d characters: %v", tc.action, len([]rune(tc.text)), err)
		}
		if !tc.sent && (!errors.Is(err, browser.ErrNotSent) || len(f.d.Calls()) != 1) {
			t.Errorf("%s of %d characters: err = %v, calls %v; want refused before loading", tc.action, len([]rune(tc.text)), err, f.d.Calls())
		}
	}
}

func TestEmptyOrControlCharacterTextIsRefused(t *testing.T) {
	for _, action := range []string{"comment", "connect", "message"} {
		target := anaHandle
		if action == "comment" {
			target = postAddr
		}
		for _, text := range []string{"", "line one\nline two", "line one\r\nline two", "a\tb"} {
			f := newFixture(t, nil)
			_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: action, Target: target, Text: text})
			if !errors.Is(err, browser.ErrNotSent) || len(f.d.Calls()) != 1 {
				t.Errorf("%s %q: err = %v, calls %v; want refused before loading", action, text, err, f.d.Calls())
			}
		}
	}
}

func TestUnknownActionIsNotSent(t *testing.T) {
	f := newFixture(t, nil)
	_, err := f.n.Act(context.Background(), f.p, fleetclient.Act{Action: "like", Target: postAddr, Text: "x"})
	if !errors.Is(err, browser.ErrNotSent) || len(f.d.Calls()) != 1 {
		t.Errorf("err = %v, calls %v; want not sent before loading", err, f.d.Calls())
	}
}
