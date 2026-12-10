package browser_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestSendLeasesActsAndReleases(t *testing.T) {
	f := &fakeFleet{}
	ch := f.channel("linkedin")

	if ch.Name() != "linkedin" {
		t.Fatalf("Name = %q, want linkedin", ch.Name())
	}

	out := channel.Outbound{
		MessageID: 41,
		Action:    "comment",
		Handle:    "in/example",
		To:        "https://example.com/posts/1",
		Body:      "Happy to help with booking pages.",
	}
	extID, err := ch.Send(t.Context(), out)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if extID != "urn:li:comment:1" {
		t.Errorf("externalID = %q, want urn:li:comment:1", extID)
	}

	if !slices.Equal(f.calls, []string{"lease", "act", "release"}) {
		t.Errorf("calls = %v, want [lease act release]", f.calls)
	}
	if !slices.Equal(f.released, []string{"lease-1"}) {
		t.Errorf("released = %v, want [lease-1]", f.released)
	}
	wantAct := fleetclient.Act{
		LeaseID:   "lease-1",
		Network:   "linkedin",
		Action:    "comment",
		Handle:    "in/example",
		Target:    "https://example.com/posts/1",
		Text:      "Happy to help with booking pages.",
		MessageID: 41,
	}
	if f.lastAct != wantAct {
		t.Errorf("act = %+v, want %+v", f.lastAct, wantAct)
	}
}

func TestBusyEnvironmentIsNotSentWithRetryAt(t *testing.T) {
	if !errors.Is(browser.ErrBusy, channel.ErrNotSent) {
		t.Fatal("ErrBusy must wrap channel.ErrNotSent")
	}

	retryAt := time.Date(2026, 12, 1, 9, 35, 0, 0, time.UTC)
	const holder = "ag_cccccccccccc"
	f := &fakeFleet{onLease: func() (fleetclient.Lease, error) {
		return fleetclient.Lease{}, refusal(fleetclient.Refusal{Reason: "lease_held", HolderAgentID: holder, RetryAt: retryAt})
	}}
	ch := f.channel("linkedin")

	checkBusy := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, browser.ErrBusy) || !errors.Is(err, channel.ErrNotSent) {
			t.Fatalf("err = %v, want ErrBusy wrapping ErrNotSent", err)
		}
		var ref *fleetclient.Refusal
		if !errors.As(err, &ref) {
			t.Fatalf("err = %v, want *fleetclient.Refusal", err)
		}
		if ref.Reason != "lease_held" || ref.HolderAgentID != holder || !ref.RetryAt.Equal(retryAt) {
			t.Errorf("refusal = %+v, want lease_held by %s until %v", ref, holder, retryAt)
		}
	}

	t.Run("send", func(t *testing.T) {
		f.calls = nil
		_, err := ch.Send(t.Context(), channel.Outbound{Action: "message", Handle: "in/example", To: "in/example", Body: "Hi."})
		checkBusy(t, err)
		if !slices.Equal(f.calls, []string{"lease"}) {
			t.Errorf("calls = %v, want only [lease]", f.calls)
		}
	})
	t.Run("fetch", func(t *testing.T) {
		_, err := ch.Fetch(t.Context(), time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
		checkBusy(t, err)
	})
	t.Run("search", func(t *testing.T) {
		_, err := ch.Search(t.Context(), "booking page")
		checkBusy(t, err)
	})
}

func TestRefusalIsNotSent(t *testing.T) {
	actReasons := []string{
		"lease_lost",
		"account_stopped",
		"account_not_live",
		"account_cap",
		"suppressed",
		"held",
		"challenge",
		"page_changed",
		"not_sent",
	}
	for _, reason := range actReasons {
		t.Run("act/"+reason, func(t *testing.T) {
			f := &fakeFleet{onAct: func(context.Context) (fleetclient.ActResult, error) {
				return fleetclient.ActResult{}, refusal(fleetclient.Refusal{Reason: reason})
			}}
			_, err := f.channel("linkedin").Send(t.Context(), channel.Outbound{
				MessageID: 9, Action: "connect", Handle: "in/example", To: "in/example", Body: "Hello.",
			})
			if !errors.Is(err, channel.ErrNotSent) {
				t.Fatalf("err = %v, want channel.ErrNotSent", err)
			}
			if errors.Is(err, browser.ErrBusy) {
				t.Errorf("err = %v, should not be ErrBusy", err)
			}
			var ref *fleetclient.Refusal
			if !errors.As(err, &ref) || ref.Reason != reason {
				t.Errorf("refusal = %+v, want reason %q", ref, reason)
			}
			if !slices.Equal(f.calls, []string{"lease", "act", "release"}) {
				t.Errorf("calls = %v, want [lease act release]", f.calls)
			}
		})
	}

	t.Run("lease/another_refusal", func(t *testing.T) {
		f := &fakeFleet{onLease: func() (fleetclient.Lease, error) {
			return fleetclient.Lease{}, refusal(fleetclient.Refusal{Reason: "account_stopped"})
		}}
		_, err := f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "message"})
		var ref *fleetclient.Refusal
		if !errors.Is(err, channel.ErrNotSent) || errors.Is(err, browser.ErrBusy) || !errors.As(err, &ref) {
			t.Fatalf("err = %v, want ErrNotSent with *Refusal (not ErrBusy)", err)
		}
	})

	t.Run("lease/no_environment", func(t *testing.T) {
		f := &fakeFleet{onLease: func() (fleetclient.Lease, error) {
			return fleetclient.Lease{}, fleetclient.ErrNoEnvironment
		}}
		_, err := f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "message"})
		if !errors.Is(err, channel.ErrNotSent) || !errors.Is(err, fleetclient.ErrNoEnvironment) {
			t.Fatalf("err = %v, want ErrNotSent wrapping ErrNoEnvironment", err)
		}
	})
}

// Any failure that is not the fleet's refusal leaves the outcome unknown, so
// the send is never retried as if it had not gone (invariant 2).
func TestNoAnswerIsAnUnknownOutcome(t *testing.T) {
	checkUnknown := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("Send succeeded, want an error")
		}
		if errors.Is(err, channel.ErrNotSent) || errors.Is(err, browser.ErrBusy) {
			t.Fatalf("err = %v, must NOT wrap ErrNotSent or ErrBusy", err)
		}
	}

	t.Run("act fails after its final step", func(t *testing.T) {
		f := &fakeFleet{onAct: func(context.Context) (fleetclient.ActResult, error) {
			return fleetclient.ActResult{}, errors.New("acting on linkedin: the outcome is unknown")
		}}
		_, err := f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "comment"})
		checkUnknown(t, err)
	})

	t.Run("timeout", func(t *testing.T) {
		f := &fakeFleet{onAct: func(ctx context.Context) (fleetclient.ActResult, error) {
			<-ctx.Done()
			return fleetclient.ActResult{}, ctx.Err()
		}}
		ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
		defer cancel()

		_, err := f.channel("linkedin").Send(ctx, channel.Outbound{Action: "message"})
		checkUnknown(t, err)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the deadline", err)
		}
	})

	t.Run("lease fails without a refusal", func(t *testing.T) {
		f := &fakeFleet{onLease: func() (fleetclient.Lease, error) {
			return fleetclient.Lease{}, errors.New("reading the registry: database is locked")
		}}
		_, err := f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "message"})
		checkUnknown(t, err)
	})
}

func TestReleaseFollowsEveryOutcome(t *testing.T) {
	t.Run("send, fetch and search outcomes", func(t *testing.T) {
		failed := errors.New("the outcome is unknown")
		cases := []struct {
			name string
			run  func(*testing.T, *fakeFleet)
		}{
			{"send ok", func(t *testing.T, f *fakeFleet) {
				_, _ = f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "comment"})
			}},
			{"send refusal", func(t *testing.T, f *fakeFleet) {
				f.onAct = func(context.Context) (fleetclient.ActResult, error) {
					return fleetclient.ActResult{}, refusal(fleetclient.Refusal{Reason: "account_cap"})
				}
				_, _ = f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "comment"})
			}},
			{"send unknown outcome", func(t *testing.T, f *fakeFleet) {
				f.onAct = func(context.Context) (fleetclient.ActResult, error) { return fleetclient.ActResult{}, failed }
				_, _ = f.channel("linkedin").Send(t.Context(), channel.Outbound{Action: "comment"})
			}},
			{"send timeout still releases", func(t *testing.T, f *fakeFleet) {
				f.onAct = func(ctx context.Context) (fleetclient.ActResult, error) {
					<-ctx.Done()
					return fleetclient.ActResult{}, ctx.Err()
				}
				ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
				defer cancel()
				_, _ = f.channel("linkedin").Send(ctx, channel.Outbound{Action: "comment"})
			}},
			{"fetch ok", func(t *testing.T, f *fakeFleet) {
				_, _ = f.channel("linkedin").Fetch(t.Context(), time.Time{})
			}},
			{"fetch error", func(t *testing.T, f *fakeFleet) {
				f.onRead = func() ([]fleetclient.ReadItem, error) {
					return nil, refusal(fleetclient.Refusal{Reason: "read_limit"})
				}
				_, _ = f.channel("linkedin").Fetch(t.Context(), time.Time{})
			}},
			{"search ok", func(t *testing.T, f *fakeFleet) {
				_, _ = f.channel("linkedin").Search(t.Context(), "booking page")
			}},
			{"search error", func(t *testing.T, f *fakeFleet) {
				f.onRead = func() ([]fleetclient.ReadItem, error) { return nil, failed }
				_, _ = f.channel("linkedin").Search(t.Context(), "booking page")
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := &fakeFleet{}
				tc.run(t, f)
				if !slices.Equal(f.released, []string{"lease-1"}) {
					t.Errorf("released = %v, want [lease-1]", f.released)
				}
			})
		}
	})

	t.Run("failed release logs warn without content and keeps result", func(t *testing.T) {
		var logs bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		t.Cleanup(func() { slog.SetDefault(prev) })

		f := &fakeFleet{onRelease: func() error { return errors.New("the registry is busy") }}
		ch := f.channel("linkedin")

		const (
			secretHandle = "in/private-lead"
			secretTarget = "https://example.com/posts/private"
			secretBody   = "Private message body text"
			secretPhrase = "private search phrase"
		)

		extID, err := ch.Send(t.Context(), channel.Outbound{
			MessageID: 12, Action: "comment", Handle: secretHandle, To: secretTarget, Body: secretBody,
		})
		if err != nil || extID != "urn:li:comment:1" {
			t.Fatalf("Send = (%q, %v), want (urn:li:comment:1, nil)", extID, err)
		}

		items, err := ch.Search(t.Context(), secretPhrase)
		if err != nil || len(items) != 0 {
			t.Fatalf("Search = (%v, %v), want empty nil", items, err)
		}

		f.onAct = func(context.Context) (fleetclient.ActResult, error) {
			return fleetclient.ActResult{}, refusal(fleetclient.Refusal{Reason: "account_cap"})
		}
		_, err = ch.Send(t.Context(), channel.Outbound{
			MessageID: 13, Action: "message", Handle: secretHandle, To: secretHandle, Body: secretBody,
		})
		if !errors.Is(err, channel.ErrNotSent) {
			t.Fatalf("Send refusal with failed release = %v, want ErrNotSent", err)
		}

		out := logs.String()
		if !strings.Contains(out, "level=WARN") {
			t.Errorf("logs = %q, want WARN entry on release failure", out)
		}
		for _, forbidden := range []string{secretHandle, secretTarget, secretBody, secretPhrase} {
			if strings.Contains(out, forbidden) {
				t.Errorf("logs leaked %q: %s", forbidden, out)
			}
		}
	})
}
