package postiz_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

const key = "pz-test-key-1b7c"

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// newChannel returns a channel for network whose secrets store holds key,
// unless key is empty.
func newChannel(t *testing.T, fake *postiztest.Server, network, key string) *postiz.Channel {
	t.Helper()
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		if err := sec.Set("postiz_key", key); err != nil {
			t.Fatal(err)
		}
	}
	return postiz.New(fake.URL, sec, network, &http.Client{}, clock.NewFake(now))
}

func TestPublishCreatesOnePostOfTypeNowOnTheNetworksAccount(t *testing.T) {
	fake := postiztest.New(t)
	fake.AddAccount(key, "mastodon", "Example Studio")
	acc := fake.AddAccount(key, "bluesky", "Example Studio")
	c := newChannel(t, fake, "bluesky", key)

	id, err := c.Publish(context.Background(), channel.Post{PostTargetID: 7, Body: "New work this week."})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if id == "" {
		t.Fatal("Publish returned no id")
	}
	got := fake.Created()
	want := []postiztest.Created{{Key: key, Type: "now", IntegrationID: acc, SettingsType: "bluesky", Content: "New work this week."}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("created = %+v, want %+v", got, want)
	}
	if c.Name() != "bluesky" {
		t.Fatalf("Name = %q", c.Name())
	}
}

func TestPublishWithoutOneAccountIsNotSent(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*postiztest.Server)
		key   string
	}{
		{"no key", func(f *postiztest.Server) { f.AddAccount(key, "bluesky", "a") }, ""},
		{"no account", func(f *postiztest.Server) { f.AddAccount(key, "mastodon", "a") }, key},
		{"two accounts", func(f *postiztest.Server) {
			f.AddAccount(key, "bluesky", "a")
			f.AddAccount(key, "bluesky", "b")
		}, key},
		{"unknown key", func(f *postiztest.Server) { f.AddAccount(key, "bluesky", "a") }, "pz-other-key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := postiztest.New(t)
			tt.setup(fake)
			_, err := newChannel(t, fake, "bluesky", tt.key).Publish(context.Background(), channel.Post{Body: "Hello."})
			if !errors.Is(err, channel.ErrNotSent) {
				t.Fatalf("err = %v, want ErrNotSent", err)
			}
			if n := len(fake.Created()); n != 0 {
				t.Fatalf("%d posts created, want none", n)
			}
		})
	}
}

func TestRefusalIsNotSentAndTimeoutIsUnknown(t *testing.T) {
	tests := []struct {
		name        string
		setup       func(*postiztest.Server)
		wantNotSent bool
	}{
		{"bad request", func(f *postiztest.Server) { f.Refuse(http.StatusBadRequest) }, true},
		{"rate limit", func(f *postiztest.Server) { f.Refuse(http.StatusTooManyRequests) }, true},
		{"server error", func(f *postiztest.Server) { f.Refuse(http.StatusBadGateway) }, false},
		{"timeout", func(f *postiztest.Server) { f.Stall() }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := postiztest.New(t)
			fake.AddAccount(key, "mastodon", "a")
			tt.setup(fake)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			_, err := newChannel(t, fake, "mastodon", key).Publish(ctx, channel.Post{Body: "Hello."})
			if err == nil {
				t.Fatal("Publish succeeded, want an error")
			}
			if got := errors.Is(err, channel.ErrNotSent); got != tt.wantNotSent {
				t.Fatalf("errors.Is(err, ErrNotSent) = %v, want %v (err %v)", got, tt.wantNotSent, err)
			}
		})
	}
}

func TestOutcomeReadsLinkAndFailure(t *testing.T) {
	fake := postiztest.New(t)
	fake.AddAccount(key, "mastodon", "a")
	c := newChannel(t, fake, "mastodon", key)
	ctx := context.Background()
	publish := func() string {
		id, err := c.Publish(ctx, channel.Post{Body: "Hello."})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pending, published, failed := publish(), publish(), publish()
	fake.SetOutcome(published, "PUBLISHED", "https://social.example.com/@studio/1", "")
	fake.SetOutcome(failed, "ERROR", "", "The account was suspended")

	tests := []struct {
		id   string
		want channel.PostOutcome
	}{
		{pending, channel.PostOutcome{Status: "pending"}},
		{published, channel.PostOutcome{Status: "published", URL: "https://social.example.com/@studio/1", At: now}},
		{failed, channel.PostOutcome{Status: "failed", Error: "The account was suspended"}},
		{"post-unknown", channel.PostOutcome{Status: "pending"}},
	}
	for _, tt := range tests {
		got, err := c.Outcome(ctx, tt.id)
		if err != nil {
			t.Fatalf("Outcome(%s): %v", tt.id, err)
		}
		if got.Status != tt.want.Status || got.URL != tt.want.URL || got.Error != tt.want.Error ||
			(tt.want.Status == "published" && !got.At.Equal(tt.want.At)) {
			t.Errorf("Outcome(%s) = %+v, want %+v", tt.id, got, tt.want)
		}
	}
}

func TestHealthStoppedWhenAccountIsDisabled(t *testing.T) {
	fake := postiztest.New(t)
	acc := fake.AddAccount(key, "bluesky", "a")
	ctx := context.Background()
	if h := newChannel(t, fake, "bluesky", key).Health(ctx); h.Status != "ok" || !h.LastSuccess.Equal(now) {
		t.Fatalf("Health = %+v, want ok", h)
	}
	fake.Disable(acc)
	if h := newChannel(t, fake, "bluesky", key).Health(ctx); h.Status != "stopped" {
		t.Fatalf("Health = %+v, want stopped", h)
	}
	if h := newChannel(t, fake, "mastodon", key).Health(ctx); h.Status != "disabled" {
		t.Fatalf("Health without an account = %+v, want disabled", h)
	}
	if h := newChannel(t, fake, "bluesky", "").Health(ctx); h.Status != "disabled" {
		t.Fatalf("Health without a key = %+v, want disabled", h)
	}
}

func TestAccountsListsOnlyThatKeysWorkspace(t *testing.T) {
	fake := postiztest.New(t)
	mine := fake.AddAccount(key, "bluesky", "Example Studio")
	fake.AddAccount("pz-other-key", "mastodon", "Someone Else")
	got, err := postiz.Accounts(context.Background(), fake.URL, key, &http.Client{})
	if err != nil {
		t.Fatal(err)
	}
	want := []postiz.Account{{ID: mine, Network: "bluesky", Name: "Example Studio"}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("Accounts = %+v, want %+v", got, want)
	}
}

func TestKeyNeverInAnErrorOrLog(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	fake := postiztest.New(t)
	fake.AddAccount(key, "bluesky", "a")
	ctx := context.Background()
	var errs []error
	keep := func(_ any, err error) { errs = append(errs, err) }

	keep(postiz.Accounts(ctx, fake.URL, key+"-wrong", &http.Client{}))
	keep(newChannel(t, fake, "mastodon", key).Publish(ctx, channel.Post{Body: "Hello."}))
	fake.Refuse(http.StatusTooManyRequests)
	keep(newChannel(t, fake, "bluesky", key).Publish(ctx, channel.Post{Body: "Hello."}))
	fake.Refuse(http.StatusInternalServerError)
	keep(newChannel(t, fake, "bluesky", key).Publish(ctx, channel.Post{Body: "Hello."}))
	keep(postiz.Accounts(ctx, "http://127.0.0.1:1/api/public/v1", key, &http.Client{}))
	h := newChannel(t, fake, "mastodon", key).Health(ctx)

	for _, err := range errs {
		if err == nil {
			t.Fatal("a call that should fail succeeded")
		}
		if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "Hello.") {
			t.Errorf("error carries the key or the body: %v", err)
		}
	}
	if strings.Contains(h.Reason, key) || strings.Contains(logs.String(), key) {
		t.Errorf("key in health reason %q or logs %q", h.Reason, logs.String())
	}
}

func TestAnswersAreBoundedAndRedirectsNotFollowed(t *testing.T) {
	var reachedOther bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reachedOther = true }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("big") {
			_, _ = w.Write([]byte(`[` + strings.Repeat(" ", 2<<20) + `]`))
			return
		}
		http.Redirect(w, r, other.URL+"/integrations", http.StatusFound)
	}))
	defer srv.Close()

	if _, err := postiz.Accounts(context.Background(), srv.URL, key, &http.Client{}); err == nil || reachedOther {
		t.Fatalf("redirect: err = %v, reached other host = %v", err, reachedOther)
	}
	if _, err := postiz.Accounts(context.Background(), srv.URL+"/x?big=1&", key, &http.Client{}); err == nil {
		t.Fatal("an answer over the size limit was accepted")
	}
}
