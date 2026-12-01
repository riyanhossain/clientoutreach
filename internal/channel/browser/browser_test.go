package browser_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestSendLeasesActsAndReleases(t *testing.T) {
	f := newFakeFleet(t)
	ch := f.channel("linkedin", nil)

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

	calls, released, act, _ := f.snapshot()
	if !slices.Equal(calls, []string{"lease", "act", "release"}) {
		t.Errorf("calls = %v, want [lease act release]", calls)
	}
	if !slices.Equal(released, []string{"lease-1"}) {
		t.Errorf("released = %v, want [lease-1]", released)
	}
	wantAct := fleetclient.Act{
		Slot:      2,
		LeaseID:   "lease-1",
		Network:   "linkedin",
		Action:    "comment",
		Handle:    "in/example",
		Target:    "https://example.com/posts/1",
		Text:      "Happy to help with booking pages.",
		MessageID: 41,
	}
	if act != wantAct {
		t.Errorf("act = %+v, want %+v", act, wantAct)
	}
}

func TestBusyEnvironmentIsNotSentWithRetryAt(t *testing.T) {
	if !errors.Is(browser.ErrBusy, channel.ErrNotSent) {
		t.Fatal("ErrBusy must wrap channel.ErrNotSent")
	}

	retryAt := time.Date(2026, 12, 1, 9, 35, 0, 0, time.UTC)
	f := newFakeFleet(t)
	f.onLease = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Lease) {
		writeRefusal(w, fleetclient.Refusal{Reason: "lease_held", HolderSlot: 3, RetryAt: retryAt})
	}
	ch := f.channel("linkedin", nil)

	checkBusy := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, browser.ErrBusy) || !errors.Is(err, channel.ErrNotSent) {
			t.Fatalf("err = %v, want ErrBusy wrapping ErrNotSent", err)
		}
		var ref *fleetclient.Refusal
		if !errors.As(err, &ref) {
			t.Fatalf("err = %v, want *fleetclient.Refusal", err)
		}
		if ref.Reason != "lease_held" || ref.HolderSlot != 3 || !ref.RetryAt.Equal(retryAt) {
			t.Errorf("refusal = %+v, want lease_held by slot 3 until %v", ref, retryAt)
		}
	}

	t.Run("send", func(t *testing.T) {
		_, err := ch.Send(t.Context(), channel.Outbound{Action: "message", Handle: "in/example", To: "in/example", Body: "Hi."})
		checkBusy(t, err)
		calls, _, _, _ := f.snapshot()
		if !slices.Equal(calls, []string{"lease"}) {
			t.Errorf("calls = %v, want only [lease]", calls)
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
			f := newFakeFleet(t)
			f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
				writeRefusal(w, fleetclient.Refusal{Reason: reason})
			}
			_, err := f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{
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
			calls, _, _, _ := f.snapshot()
			if !slices.Equal(calls, []string{"lease", "act", "release"}) {
				t.Errorf("calls = %v, want [lease act release]", calls)
			}
		})
	}

	t.Run("lease/other_409", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onLease = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Lease) {
			writeRefusal(w, fleetclient.Refusal{Reason: "account_stopped"})
		}
		_, err := f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "message"})
		var ref *fleetclient.Refusal
		if !errors.Is(err, channel.ErrNotSent) || errors.Is(err, browser.ErrBusy) || !errors.As(err, &ref) {
			t.Fatalf("err = %v, want ErrNotSent with *Refusal (not ErrBusy)", err)
		}
	})

	t.Run("lease/404_no_environment", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onLease = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Lease) {
			w.WriteHeader(http.StatusNotFound)
		}
		_, err := f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "message"})
		if !errors.Is(err, channel.ErrNotSent) || !errors.Is(err, fleetclient.ErrNoEnvironment) {
			t.Fatalf("err = %v, want ErrNotSent wrapping ErrNoEnvironment", err)
		}
	})
}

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

	t.Run("502", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
			w.WriteHeader(http.StatusBadGateway)
		}
		_, err := f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "comment"})
		checkUnknown(t, err)
		if !errors.Is(err, fleetclient.ErrUnreachable) {
			t.Errorf("err = %v, want ErrUnreachable", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		f := newFakeFleet(t)
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		f.onAct = func(http.ResponseWriter, *http.Request, fleetclient.Act) { <-release }
		ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
		defer cancel()

		_, err := f.channel("linkedin", nil).Send(ctx, channel.Outbound{Action: "message"})
		checkUnknown(t, err)
		if !errors.Is(err, fleetclient.ErrUnreachable) {
			t.Errorf("err = %v, want ErrUnreachable", err)
		}
	})

	t.Run("connection refused before lease", func(t *testing.T) {
		closed := httptest.NewServer(http.NotFoundHandler())
		url := closed.URL
		closed.Close()

		ch := browser.New("linkedin", fleetclient.New(url, testToken, 2, &http.Client{}))
		_, err := ch.Send(t.Context(), channel.Outbound{Action: "message"})
		checkUnknown(t, err)
		if !errors.Is(err, fleetclient.ErrUnreachable) {
			t.Errorf("err = %v, want ErrUnreachable", err)
		}
	})

	t.Run("connection refused on act", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onLease = func(w http.ResponseWriter, _ *http.Request, req fleetclient.Lease) {
			// Closing the listener after answering with Connection: close forces
			// the next HTTP call (/act) to dial a fresh socket and get ECONNREFUSED.
			w.Header().Set("Connection", "close")
			writeJSON(w, http.StatusOK, fleetclient.Lease{Slot: req.Slot, ID: "lease-1"})
			_ = f.srv.Listener.Close()
		}
		_, err := f.channel("linkedin", &http.Client{}).Send(t.Context(), channel.Outbound{Action: "message"})
		checkUnknown(t, err)
		if !errors.Is(err, fleetclient.ErrUnreachable) {
			t.Errorf("err = %v, want ErrUnreachable", err)
		}
	})

	t.Run("unreadable 200 and unreadable 409", func(t *testing.T) {
		for _, status := range []int{http.StatusOK, http.StatusConflict} {
			f := newFakeFleet(t)
			f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("not json"))
			}
			_, err := f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "comment"})
			checkUnknown(t, err)
		}
	})

	t.Run("401 on act", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
			w.WriteHeader(http.StatusUnauthorized)
		}
		_, err := f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "comment"})
		checkUnknown(t, err)
		if !errors.Is(err, fleetclient.ErrUnauthorized) {
			t.Errorf("err = %v, want ErrUnauthorized", err)
		}
	})
}

func TestReleaseFollowsEveryOutcome(t *testing.T) {
	t.Run("send, fetch and search outcomes", func(t *testing.T) {
		cases := []struct {
			name string
			run  func(*testing.T, *fakeFleet)
		}{
			{"send ok", func(t *testing.T, f *fakeFleet) {
				_, _ = f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "comment"})
			}},
			{"send refusal", func(t *testing.T, f *fakeFleet) {
				f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
					writeRefusal(w, fleetclient.Refusal{Reason: "account_cap"})
				}
				_, _ = f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "comment"})
			}},
			{"send 502", func(t *testing.T, f *fakeFleet) {
				f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
					w.WriteHeader(http.StatusBadGateway)
				}
				_, _ = f.channel("linkedin", nil).Send(t.Context(), channel.Outbound{Action: "comment"})
			}},
			{"send timeout still releases", func(t *testing.T, f *fakeFleet) {
				done := make(chan struct{})
				t.Cleanup(func() { close(done) })
				f.onAct = func(http.ResponseWriter, *http.Request, fleetclient.Act) { <-done }
				ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
				defer cancel()
				_, _ = f.channel("linkedin", nil).Send(ctx, channel.Outbound{Action: "comment"})
			}},
			{"fetch ok", func(t *testing.T, f *fakeFleet) {
				_, _ = f.channel("linkedin", nil).Fetch(t.Context(), time.Time{})
			}},
			{"fetch error", func(t *testing.T, f *fakeFleet) {
				f.onRead = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Read) {
					writeRefusal(w, fleetclient.Refusal{Reason: "read_limit"})
				}
				_, _ = f.channel("linkedin", nil).Fetch(t.Context(), time.Time{})
			}},
			{"search ok", func(t *testing.T, f *fakeFleet) {
				_, _ = f.channel("linkedin", nil).Search(t.Context(), "booking page")
			}},
			{"search error", func(t *testing.T, f *fakeFleet) {
				f.onRead = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Read) {
					w.WriteHeader(http.StatusBadGateway)
				}
				_, _ = f.channel("linkedin", nil).Search(t.Context(), "booking page")
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := newFakeFleet(t)
				tc.run(t, f)
				_, released, _, _ := f.snapshot()
				if !slices.Equal(released, []string{"lease-1"}) {
					t.Errorf("released = %v, want [lease-1]", released)
				}
			})
		}
	})

	t.Run("failed release logs warn without content and keeps result", func(t *testing.T) {
		var logs bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		t.Cleanup(func() { slog.SetDefault(prev) })

		f := newFakeFleet(t)
		f.onRelease = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Lease) {
			w.WriteHeader(http.StatusInternalServerError)
		}
		ch := f.channel("linkedin", nil)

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

		f.onAct = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Act) {
			writeRefusal(w, fleetclient.Refusal{Reason: "account_cap"})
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
		for _, forbidden := range []string{secretHandle, secretTarget, secretBody, secretPhrase, testToken} {
			if strings.Contains(out, forbidden) {
				t.Errorf("logs leaked %q: %s", forbidden, out)
			}
		}
	})
}
