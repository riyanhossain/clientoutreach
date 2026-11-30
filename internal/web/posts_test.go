package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

const postsTestKey = "postiz-posts-key-5559999"

var postsProfile = settings.OwnerProfile{
	Name:            "Sam Example",
	BusinessName:    "Northlane Studio",
	BusinessAddress: "418 Cedar Street, Springfield",
	BookingURL:      "https://northlane.example/call",
	Portfolio: []settings.PortfolioItem{
		{Title: "Bluebird Dental", URL: "https://northlane.example/work/bluebird", Summary: "Mobile booking flow"},
	},
}

type postsFixture struct {
	fixture
	posts      *posts.Service
	guard      *safety.Guard
	postiz     *postiztest.Server
	secrets    *secrets.Store
	publishers map[string]channel.Publisher
}

func newPostsFixture(t *testing.T) postsFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := st.SetProfile(t.Context(), postsProfile); err != nil {
		t.Fatalf("setting profile: %v", err)
	}
	if err := st.SetPublishNetworks(t.Context(), []string{"bluesky", "mastodon"}); err != nil {
		t.Fatalf("setting publish networks: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk)
	ps := posts.New(db, st, log, clk)
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets: %v", err)
	}
	if err := sec.Set("postiz_key", postsTestKey); err != nil {
		t.Fatalf("setting postiz key: %v", err)
	}
	pz := postiztest.New(t)
	pz.AddAccount(postsTestKey, "bluesky", "@northlane.example")
	pz.AddAccount(postsTestKey, "mastodon", "@northlane@social.northlane.example")
	pubs := map[string]channel.Publisher{}
	for _, net := range settings.SocialNetworks() {
		pubs[net] = postiz.New(pz.URL, sec, net, http.DefaultClient, clk)
	}
	srv := httptest.NewServer(web.New(web.Deps{
		DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Leads: leads.New(db, log, clk), Guard: g,
		Approvals: approval.New(db, st, log, clk), Notifier: n,
		Messages: message.New(db, clk), Posts: ps,
		PostizAPI: pz.URL, Publishers: pubs, Secrets: sec,
	}).Handler())
	t.Cleanup(srv.Close)
	return postsFixture{
		fixture:    fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		posts:      ps,
		guard:      g,
		postiz:     pz,
		secrets:    sec,
		publishers: pubs,
	}
}

func (f postsFixture) postForm(t *testing.T, path string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = f.sameOrigin("/posts")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (f postsFixture) addDrafts(t *testing.T, weekOf string, ps ...posts.Post) []posts.Post {
	t.Helper()
	if err := f.posts.InsertDrafts(t.Context(), weekOf, ps); err != nil {
		t.Fatalf("InsertDrafts(%s): %v", weekOf, err)
	}
	got, err := f.posts.Week(t.Context(), weekOf)
	if err != nil {
		t.Fatalf("Week(%s): %v", weekOf, err)
	}
	return got
}

func TestPostsScreenShowsTheWeekAndItsProblems(t *testing.T) {
	f := newPostsFixture(t)
	week := "2026-11-23"
	mon := time.Date(2026, 11, 23, 13, 0, 0, 0, time.UTC)
	tooLong := strings.Repeat("a", 310) + " like @exampleclinic"
	f.addDrafts(t, week,
		posts.Post{
			Body:        "Booking pages should fit one phone screen: https://northlane.example/work/bluebird",
			ScheduledAt: mon,
			Networks:    []string{"bluesky", "mastodon"},
		},
		posts.Post{
			Body:        tooLong,
			ScheduledAt: mon.AddDate(0, 0, 1),
			Networks:    []string{"bluesky", "mastodon"},
		},
		posts.Post{
			Body:        "Two website rebuild slots open next month at https://northlane.example/call",
			ScheduledAt: mon.AddDate(0, 0, 2),
			Networks:    []string{"bluesky", "mastodon"},
			Missing:     []string{"Mobile load time before and after the rebuild"},
		},
	)

	raw := f.get(t, "/posts")
	page := text(raw)

	for _, want := range []string{
		"Week of Mon 23 Nov",
		"Ready to approve",
		"Needs fixing",
		"Missing fact",
		"300-character limit",
		"@exampleclinic",
		"Mobile load time before and after the rebuild",
		"Bluesky",
		"Mastodon",
		"Approve the week",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("GET /posts lacks %q:\n%s", want, page)
		}
	}
	if !strings.Contains(raw, `action="/posts/week/2026-11-23/approve"`) {
		t.Errorf("GET /posts lacks Approve the week form action:\n%s", raw)
	}
	if !strings.Contains(raw, `href="/posts"`) {
		t.Errorf("sidebar lacks Posts link:\n%s", raw)
	}
}

func TestApproveWeekButtonApprovesOnlyCleanPosts(t *testing.T) {
	f := newPostsFixture(t)
	week := "2026-11-23"
	mon := time.Date(2026, 11, 23, 13, 0, 0, 0, time.UTC)
	inserted := f.addDrafts(t, week,
		posts.Post{Body: "First clean post for the week.", ScheduledAt: mon, Networks: []string{"bluesky", "mastodon"}},
		posts.Post{Body: "Second clean post for the week.", ScheduledAt: mon.AddDate(0, 0, 1), Networks: []string{"bluesky", "mastodon"}},
		posts.Post{Body: "Mentions @someone which is blocked.", ScheduledAt: mon.AddDate(0, 0, 2), Networks: []string{"bluesky", "mastodon"}},
		posts.Post{Body: "Clean body but missing a fact.", ScheduledAt: mon.AddDate(0, 0, 3), Networks: []string{"bluesky", "mastodon"}, Missing: []string{"Exact launch date"}},
	)

	where := redirectTo(t, f.postForm(t, "/posts/week/2026-11-23/approve", nil))
	if where != "/posts" {
		t.Fatalf("redirect = %q, want /posts", where)
	}

	got, err := f.posts.Week(t.Context(), week)
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	wantStatus := map[int64]string{
		inserted[0].ID: "approved",
		inserted[1].ID: "approved",
		inserted[2].ID: "draft",
		inserted[3].ID: "draft",
	}
	for _, p := range got {
		if p.Status != wantStatus[p.ID] {
			t.Errorf("post %d (%q) status = %q, want %q", p.ID, p.Body, p.Status, wantStatus[p.ID])
		}
	}
}

func TestEditOnScreenReturnsApprovedPostToDraft(t *testing.T) {
	f := newPostsFixture(t)
	week := "2026-11-16"
	mon := t0.Add(2 * time.Hour)
	inserted := f.addDrafts(t, week, posts.Post{
		Body:        "Original approved copy for clinics.",
		ScheduledAt: mon,
		Networks:    []string{"bluesky", "mastodon"},
	})
	id := inserted[0].ID
	if err := f.posts.Approve(t.Context(), id); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	editPage := f.get(t, fmt.Sprintf("/posts?edit=%d", id))
	if !strings.Contains(editPage, fmt.Sprintf(`action="/posts/%d/edit"`, id)) {
		t.Errorf("edit page lacks form action for post %d:\n%s", id, editPage)
	}

	where := redirectTo(t, f.postForm(t, fmt.Sprintf("/posts/%d/edit", id), url.Values{
		"body": {"Revised copy that needs fresh approval."},
	}))
	if where != "/posts" {
		t.Fatalf("redirect = %q, want /posts", where)
	}

	got, _, err := f.posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "draft" {
		t.Errorf("status after edit = %q, want draft", got.Status)
	}
	if got.Body != "Revised copy that needs fresh approval." {
		t.Errorf("body = %q, want revised copy", got.Body)
	}
	if got.OriginalBody != "Original approved copy for clinics." {
		t.Errorf("original_body = %q, want original copy", got.OriginalBody)
	}
}

func TestRejectAndCancelPostsOnScreen(t *testing.T) {
	f := newPostsFixture(t)
	week := "2026-11-23"
	mon := time.Date(2026, 11, 23, 13, 0, 0, 0, time.UTC)
	inserted := f.addDrafts(t, week,
		posts.Post{Body: "Draft to reject.", ScheduledAt: mon, Networks: []string{"bluesky"}},
		posts.Post{Body: "Approved post to cancel.", ScheduledAt: mon.AddDate(0, 0, 1), Networks: []string{"bluesky"}},
	)
	if err := f.posts.Approve(t.Context(), inserted[1].ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	if where := redirectTo(t, f.postForm(t, fmt.Sprintf("/posts/%d/reject", inserted[0].ID), url.Values{"reason": {"Too close to Tuesday"}})); where != "/posts" {
		t.Fatalf("reject redirect = %q, want /posts", where)
	}
	if where := redirectTo(t, f.postForm(t, fmt.Sprintf("/posts/%d/cancel", inserted[1].ID), nil)); where != "/posts" {
		t.Fatalf("cancel redirect = %q, want /posts", where)
	}

	rej, rejTargets, err := f.posts.Get(t.Context(), inserted[0].ID)
	if err != nil || rej.Status != "rejected" || rejTargets[0].Status != "cancelled" {
		t.Errorf("rejected post = %q targets=%+v err=%v", rej.Status, rejTargets, err)
	}
	can, canTargets, err := f.posts.Get(t.Context(), inserted[1].ID)
	if err != nil || can.Status != "cancelled" || canTargets[0].Status != "cancelled" {
		t.Errorf("cancelled post = %q targets=%+v err=%v", can.Status, canTargets, err)
	}
	page := text(f.get(t, "/posts"))
	if !strings.Contains(page, "Too close to Tuesday") {
		t.Errorf("past section lacks rejection reason:\n%s", page)
	}
}

func TestPublishedLinkIsEscapedAndHTTPOnly(t *testing.T) {
	f := newPostsFixture(t)
	week := "2026-11-16"
	inserted := f.addDrafts(t, week,
		posts.Post{
			Body:        `Model body with <script>alert("body")</script>`,
			ScheduledAt: t0.Add(-time.Hour),
			Networks:    []string{"bluesky", "mastodon"},
		},
		posts.Post{
			Body:        "Second post with unsafe links and error.",
			ScheduledAt: t0.Add(-2 * time.Hour),
			Networks:    []string{"bluesky", "mastodon"},
		},
	)
	for _, p := range inserted {
		// Approve directly in DB for post 0 since body has HTML markup.
		if _, err := f.db.ExecContext(t.Context(), `UPDATE posts SET status = 'approved' WHERE id = ?`, p.ID); err != nil {
			t.Fatalf("approving post %d: %v", p.ID, err)
		}
	}
	_, t0s, err := f.posts.Get(t.Context(), inserted[0].ID)
	if err != nil {
		t.Fatalf("Get post 0: %v", err)
	}
	_, t1s, err := f.posts.Get(t.Context(), inserted[1].ID)
	if err != nil {
		t.Fatalf("Get post 1: %v", err)
	}

	goodURL := `https://bsky.example/profile/northlane.example/post/1?a=1&b="quoted"`
	if err := f.posts.MarkHandedOver(t.Context(), t0s[0].ID, "ext-1"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	if err := f.posts.MarkPublished(t.Context(), t0s[0].ID, goodURL, t0); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}
	// Plant a javascript: link directly in post_targets to ensure the web layer
	// itself enforces http/https only, even if bad data reaches the table.
	if _, err := f.db.ExecContext(t.Context(), `UPDATE post_targets SET status = 'published', url = 'javascript:alert(1)' WHERE id = ?`, t0s[1].ID); err != nil {
		t.Fatalf("planting javascript url: %v", err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE post_targets SET status = 'published', url = 'data:text/html,<script>alert(2)</script>' WHERE id = ?`, t1s[0].ID); err != nil {
		t.Fatalf("planting data url: %v", err)
	}
	if err := f.posts.MarkFailed(t.Context(), t1s[1].ID, `<img src=x onerror=alert(3)>`); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}

	raw := f.get(t, "/posts")

	for _, forbidden := range []string{
		`<script>alert("body")</script>`,
		`<script>alert(2)</script>`,
		`<img src=x onerror=alert(3)>`,
		`href="javascript:`,
		`href="data:`,
	} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("GET /posts contains unescaped or non-http content %q:\n%s", forbidden, raw)
		}
	}
	if !strings.Contains(raw, `&lt;script&gt;alert(&#34;body&#34;)&lt;/script&gt;`) {
		t.Errorf("model body was not HTML-escaped:\n%s", raw)
	}
	if !strings.Contains(raw, `&lt;img src=x onerror=alert(3)&gt;`) {
		t.Errorf("Postiz error was not HTML-escaped:\n%s", raw)
	}
	if !strings.Contains(raw, `href="https://bsky.example/profile/northlane.example/post/1?a=1&amp;b=%22quoted%22"`) {
		t.Errorf("valid https link was not rendered and escaped:\n%s", raw)
	}
}

func TestPostsRoutesRequireMatchingOrigin(t *testing.T) {
	f := newPostsFixture(t)
	week := "2026-11-23"
	mon := time.Date(2026, 11, 23, 13, 0, 0, 0, time.UTC)
	inserted := f.addDrafts(t, week, posts.Post{Body: "Clean post.", ScheduledAt: mon, Networks: []string{"bluesky"}})
	id := inserted[0].ID

	evil := http.Header{"Origin": {"https://evil.example.com"}, "Referer": {"https://evil.example.com/"}}
	for _, path := range []string{
		"/posts/week/2026-11-23/approve",
		fmt.Sprintf("/posts/%d/edit", id),
		fmt.Sprintf("/posts/%d/reject", id),
		fmt.Sprintf("/posts/%d/cancel", id),
	} {
		if resp := f.post(t, path, evil, ""); resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s from evil origin: status %d, want 403", path, resp.StatusCode)
		}
	}
	got, _, err := f.posts.Get(t.Context(), id)
	if err != nil || got.Status != "draft" || got.Body != "Clean post." {
		t.Errorf("post changed after forbidden POSTs: %+v, err=%v", got, err)
	}
}

func TestApprovalsShowsWaitingPostsCard(t *testing.T) {
	f := newPostsFixture(t)

	empty := f.get(t, "/approvals")
	if strings.Contains(empty, "Open Posts") {
		t.Errorf("Approvals shows waiting posts card when none wait:\n%s", text(empty))
	}

	week := "2026-11-23"
	mon := time.Date(2026, 11, 23, 13, 0, 0, 0, time.UTC)
	f.addDrafts(t, week,
		posts.Post{Body: "Post one.", ScheduledAt: mon, Networks: []string{"bluesky"}},
		posts.Post{Body: "Post two.", ScheduledAt: mon.AddDate(0, 0, 1), Networks: []string{"bluesky"}},
		posts.Post{Body: "Post three.", ScheduledAt: mon.AddDate(0, 0, 2), Networks: []string{"bluesky"}},
	)

	raw := f.get(t, "/approvals")
	page := text(raw)
	if !strings.Contains(page, "3 posts for the week of 23 Nov are waiting") {
		t.Errorf("Approvals lacks waiting posts count:\n%s", page)
	}
	if !strings.Contains(raw, `href="/posts"`) || !strings.Contains(page, "Open Posts") {
		t.Errorf("Approvals lacks link to Posts:\n%s", raw)
	}
}
