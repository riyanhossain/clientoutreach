package posts_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

const testPostizKey = "example-postiz-key"

type checkEnv struct {
	*env
	guard   *safety.Guard
	notify  *notify.Notifier
	sec     *secrets.Store
	postiz  *postiztest.Server
	pubs    map[string]channel.Publisher
	checker *posts.Checker
	accIDs  map[string]string
}

func newCheckEnv(t *testing.T, networks ...string) *checkEnv {
	t.Helper()
	e := newEnv(t)
	if len(networks) == 0 {
		networks = []string{"bluesky", "mastodon"}
	}
	if err := e.settings.SetPublishNetworks(t.Context(), networks); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	n := notify.New(e.db, e.clock, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(e.db, e.settings, e.log, n, e.clock)
	srv := postiztest.New(t)
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("secrets.Open: %v", err)
	}
	if err := sec.Set("postiz_key", testPostizKey); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}
	pubs := map[string]channel.Publisher{}
	accIDs := map[string]string{}
	hc := &http.Client{Timeout: 5 * time.Second}
	for _, net := range networks {
		accIDs[net] = srv.AddAccount(testPostizKey, net, "bot-"+net)
		pubs[net] = postiz.New(srv.URL, sec, net, hc, e.clock)
		if err := g.ResumeChannel(t.Context(), net); err != nil {
			t.Fatalf("ResumeChannel(%s): %v", net, err)
		}
	}
	return &checkEnv{
		env:     e,
		guard:   g,
		notify:  n,
		sec:     sec,
		postiz:  srv,
		pubs:    pubs,
		checker: posts.NewChecker(e.posts, g, pubs, e.settings, n, e.clock),
		accIDs:  accIDs,
	}
}

// handOver inserts an approved post, publishes each target through the fake
// Postiz so the fake tracks its post ID, and marks every target handed over.
func (ce *checkEnv) handOver(t *testing.T, body string, networks ...string) (posts.Post, map[string]posts.Target) {
	t.Helper()
	p, targets := ce.insertOne(t, "2026-12-07", draftPost(body, baseTime, networks...))
	if err := ce.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	byNet := map[string]posts.Target{}
	for _, tg := range targets {
		extID, err := ce.pubs[tg.Network].Publish(t.Context(), channel.Post{PostTargetID: tg.ID, Body: body})
		if err != nil {
			t.Fatalf("Publish(%s): %v", tg.Network, err)
		}
		if err := ce.posts.MarkHandedOver(t.Context(), tg.ID, extID); err != nil {
			t.Fatalf("MarkHandedOver(%s): %v", tg.Network, err)
		}
		tg.ExternalID = extID
		byNet[tg.Network] = tg
	}
	return p, byNet
}

func (ce *checkEnv) targetByNetwork(t *testing.T, postID int64, network string) posts.Target {
	t.Helper()
	_, targets, err := ce.posts.Get(t.Context(), postID)
	if err != nil {
		t.Fatalf("Get(%d): %v", postID, err)
	}
	for _, tg := range targets {
		if tg.Network == network {
			return tg
		}
	}
	t.Fatalf("target for network %q not found on post %d", network, postID)
	return posts.Target{}
}

func (ce *checkEnv) channelAlerts(t *testing.T) []notify.Alert {
	t.Helper()
	all, err := ce.notify.List(t.Context(), false)
	if err != nil {
		t.Fatalf("notify.List: %v", err)
	}
	var out []notify.Alert
	for _, a := range all {
		if a.Kind == notify.KindChannelStopped {
			out = append(out, a)
		}
	}
	return out
}

type stubPublisher struct {
	name    string
	health  channel.Health
	outcome channel.PostOutcome
	err     error
}

func (s *stubPublisher) Name() string                          { return s.name }
func (s *stubPublisher) Health(context.Context) channel.Health { return s.health }
func (s *stubPublisher) Publish(context.Context, channel.Post) (string, error) {
	return "", errors.New("unexpected Publish call")
}
func (s *stubPublisher) Outcome(context.Context, string) (channel.PostOutcome, error) {
	return s.outcome, s.err
}

func newStubCheckEnv(t *testing.T, stub *stubPublisher) (*env, *safety.Guard, *posts.Checker, int64) {
	t.Helper()
	e := newEnv(t)
	if err := e.settings.SetPublishNetworks(t.Context(), []string{stub.name}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	n := notify.New(e.db, e.clock, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(e.db, e.settings, e.log, n, e.clock)
	if err := g.ResumeChannel(t.Context(), stub.name); err != nil {
		t.Fatalf("ResumeChannel: %v", err)
	}
	p, targets := e.insertOne(t, "2026-12-07", draftPost("Stub check post.", baseTime, stub.name))
	if err := e.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := e.posts.MarkHandedOver(t.Context(), targets[0].ID, "ext-1"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	checker := posts.NewChecker(e.posts, g, map[string]channel.Publisher{stub.name: stub}, e.settings, n, e.clock)
	return e, g, checker, p.ID
}
