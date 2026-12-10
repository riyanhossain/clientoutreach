package posts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSearchMakesPeopleAndSignals(t *testing.T) {
	postAt := t0.Add(-2 * time.Hour)
	longText := "Looking for a booking site. Reach me at secret@example.com — " + strings.Repeat("x", 1200)
	e := newEnv(t, func(_ context.Context, phrase string) ([]fleetclient.ReadItem, error) {
		return []fleetclient.ReadItem{
			{
				Kind:         "post",
				URL:          "https://www.linkedin.com/feed/update/urn:li:activity:101",
				AuthorName:   "Jordan Example",
				AuthorHandle: "@IN/Jordan-Example",
				Text:         longText,
				ExternalID:   "urn:li:activity:101",
				At:           postAt,
			},
			{
				Kind:         "post",
				URL:          "https://www.linkedin.com/feed/update/urn:li:activity:102",
				AuthorName:   "Own Account",
				AuthorHandle: "in/own-account",
				Text:         "Should be skipped because FromSelf is true",
				ExternalID:   "urn:li:activity:102",
				At:           postAt,
				FromSelf:     true,
			},
		}, nil
	})
	camp := e.postsCampaign(t, "Booking Posts", "booking site")

	// Capture Info logs to ensure post text is never logged at Info.
	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "booking site")); err != nil {
		t.Fatalf("HandleSearch: %v", err)
	}

	if len(e.searcher.phrases) != 1 || e.searcher.phrases[0] != "booking site" {
		t.Fatalf("searcher phrases = %v, want [booking site]", e.searcher.phrases)
	}
	if strings.Contains(logBuf.String(), "Looking for a booking site") || strings.Contains(logBuf.String(), "secret@example.com") {
		t.Fatalf("post text leaked to Info logs: %s", logBuf.String())
	}

	found, err := e.leads.List(t.Context(), leads.Filter{})
	if err != nil {
		t.Fatalf("leads.List: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("leads = %+v, want 1 person (own post skipped)", found)
	}
	l := found[0]
	if l.Kind != "person" || l.Name != "Jordan Example" || l.Source != "posts" ||
		l.SourceRef != "linkedin:in/jordan-example" || l.Website != "" || l.Segment != "B" {
		t.Errorf("lead = %+v, want person Jordan Example from posts with ref linkedin:in/jordan-example and no website", l)
	}

	ids, err := e.leads.Identities(t.Context(), l.ID)
	if err != nil {
		t.Fatalf("leads.Identities: %v", err)
	}
	if len(ids) != 1 || ids[0].Channel != "linkedin" || ids[0].Kind != "handle" ||
		ids[0].Normalized != "in/jordan-example" || !ids[0].Published {
		t.Fatalf("identities = %+v, want only one published linkedin handle (never an email)", ids)
	}

	sgs, err := e.signals.ListByLead(t.Context(), l.ID)
	if err != nil {
		t.Fatalf("signals.ListByLead: %v", err)
	}
	if len(sgs) != 1 {
		t.Fatalf("signals = %+v, want 1", sgs)
	}
	sg := sgs[0]
	if sg.CampaignID != camp.ID || sg.Channel != "linkedin" || sg.Kind != "intent_post" ||
		sg.URL != "https://www.linkedin.com/feed/update/urn:li:activity:101" ||
		sg.ExternalID != "urn:li:activity:101" || !sg.At.Equal(postAt) {
		t.Errorf("signal = %+v", sg)
	}
	if gotLen := len([]rune(sg.Text)); gotLen != 1000 {
		t.Errorf("signal text rune count = %d, want cut to 1000", gotLen)
	}
}

func TestSamePostTwiceIsOneSignal(t *testing.T) {
	postAt := t0.Add(-time.Hour)
	item := fleetclient.ReadItem{
		Kind:         "post",
		URL:          "https://www.linkedin.com/feed/update/urn:li:activity:201",
		AuthorName:   "Alex Example",
		AuthorHandle: "in/alex-example",
		Text:         "Anyone know a good Go engineer?",
		ExternalID:   "urn:li:activity:201",
		At:           postAt,
	}
	e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
		return []fleetclient.ReadItem{item}, nil
	})
	camp := e.postsCampaign(t, "Go Posts", "Go engineer")

	for range 2 {
		if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "Go engineer")); err != nil {
			t.Fatalf("HandleSearch: %v", err)
		}
	}

	found, err := e.leads.List(t.Context(), leads.Filter{})
	if err != nil || len(found) != 1 {
		t.Fatalf("leads = %+v, %v; want 1", found, err)
	}
	sgs, err := e.signals.ListByLead(t.Context(), found[0].ID)
	if err != nil || len(sgs) != 1 {
		t.Fatalf("signals = %+v, %v; want 1", sgs, err)
	}
	counts, err := e.log.CountByType(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("CountByType: %v", err)
	}
	if counts[actionlog.SignalRecorded] != 1 {
		t.Errorf("signal.recorded count = %d, want 1", counts[actionlog.SignalRecorded])
	}
}

func TestBusyEnvironmentRetriesAtRetryAt(t *testing.T) {
	retryAt := t0.Add(3 * time.Minute)
	calls := 0
	e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
		calls++
		if calls == 1 {
			ref := &fleetclient.Refusal{Reason: "lease_held", HolderAgentID: "ag_cccccccccccc", RetryAt: retryAt}
			return nil, fmt.Errorf("browser linkedin lease: %w: %w", browser.ErrBusy, ref)
		}
		return []fleetclient.ReadItem{{
			Kind: "post", URL: "https://www.linkedin.com/feed/update/urn:li:activity:301",
			AuthorName: "Sam Example", AuthorHandle: "in/sam-example",
			Text: "Need help redesigning our site.", ExternalID: "urn:li:activity:301", At: t0,
		}}, nil
	})
	_ = e.postsCampaign(t, "Busy Posts", "redesigning our site")

	// Queue through HandleSource so the running job holds a daily dedupe key,
	// exercising the real queue path.
	if err := e.campaigns.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
		t.Fatalf("HandleSource: %v", err)
	}
	if n, err := e.queue.RunOnce(t.Context()); err != nil || n != 1 {
		t.Fatalf("first RunOnce = %d, %v; want 1", n, err)
	}

	// Waiting, not failing: no job.failed action, and one queued job at retryAt.
	counts, err := e.log.CountByType(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("CountByType: %v", err)
	}
	if counts[actionlog.JobFailed] != 0 || counts[actionlog.JobDead] != 0 {
		t.Errorf("job.failed=%d job.dead=%d, want 0", counts[actionlog.JobFailed], counts[actionlog.JobDead])
	}
	var runAtMs int64
	if err := e.db.QueryRowContext(t.Context(),
		`SELECT run_at FROM jobs WHERE kind = 'source.posts.search' AND status = 'queued'`).Scan(&runAtMs); err != nil {
		t.Fatalf("finding queued retry job: %v", err)
	}
	if got := store.FromMs(runAtMs); !got.Equal(retryAt) {
		t.Fatalf("retry run_at = %v, want %v", got, retryAt)
	}

	// Before retryAt, nothing runs.
	e.clock.Advance(2 * time.Minute)
	if n, err := e.queue.RunOnce(t.Context()); err != nil || n != 0 {
		t.Fatalf("before retryAt RunOnce = %d, %v; want 0", n, err)
	}

	// At retryAt, the retry runs and records the person and signal.
	e.clock.Advance(time.Minute)
	if n, err := e.queue.RunOnce(t.Context()); err != nil || n != 1 {
		t.Fatalf("at retryAt RunOnce = %d, %v; want 1", n, err)
	}
	found, err := e.leads.List(t.Context(), leads.Filter{})
	if err != nil || len(found) != 1 || found[0].Name != "Sam Example" {
		t.Fatalf("leads after retry = %+v, %v; want Sam Example", found, err)
	}
}

func TestReadLimitWaitsUntilNextDay(t *testing.T) {
	e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
		return nil, fmt.Errorf("browser linkedin search: %w", &fleetclient.Refusal{Reason: "read_limit"})
	})
	camp := e.postsCampaign(t, "Limited Posts", "need a dev")

	if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "need a dev")); err != nil {
		t.Fatalf("HandleSearch on read_limit = %v, want nil", err)
	}

	var runAtMs int64
	if err := e.db.QueryRowContext(t.Context(),
		`SELECT run_at FROM jobs WHERE kind = 'source.posts.search' AND status = 'queued'`).Scan(&runAtMs); err != nil {
		t.Fatalf("finding next-day job: %v", err)
	}
	want := time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC)
	if got := store.FromMs(runAtMs); !got.Equal(want) {
		t.Errorf("read_limit retry run_at = %v, want next day %v", got, want)
	}
}

func TestNoEnvironmentAndUnreadableAccountEndQuietly(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"no environment", fmt.Errorf("browser linkedin lease: %w", fleetclient.ErrNoEnvironment)},
		{"account stopped", fmt.Errorf("browser linkedin search: %w", &fleetclient.Refusal{Reason: "account_stopped"})},
		{"account not live", fmt.Errorf("browser linkedin search: %w", &fleetclient.Refusal{Reason: "account_not_live"})},
		{"challenge", fmt.Errorf("browser linkedin search: %w", &fleetclient.Refusal{Reason: "challenge"})},
		{"page changed", fmt.Errorf("browser linkedin search: %w", &fleetclient.Refusal{Reason: "page_changed"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
				return nil, tc.err
			})
			camp := e.postsCampaign(t, "Quiet Posts", "need help")

			if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "need help")); err != nil {
				t.Fatalf("HandleSearch = %v, want nil", err)
			}
			var queued int
			if err := e.db.QueryRowContext(t.Context(),
				`SELECT COUNT(*) FROM jobs WHERE kind = 'source.posts.search' AND status = 'queued'`).Scan(&queued); err != nil {
				t.Fatalf("counting queued jobs: %v", err)
			}
			if queued != 0 {
				t.Errorf("queued retry jobs = %d, want 0", queued)
			}
		})
	}
}

func TestLeaseRefusalWithoutRetryAtAndTransientErrors(t *testing.T) {
	t.Run("lease_lost retries after default wait", func(t *testing.T) {
		e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
			return nil, fmt.Errorf("browser linkedin search: %w", &fleetclient.Refusal{Reason: "lease_lost"})
		})
		camp := e.postsCampaign(t, "Lost Lease", "need a dev")

		if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "need a dev")); err != nil {
			t.Fatalf("HandleSearch on lease_lost = %v, want nil", err)
		}
		var runAtMs int64
		if err := e.db.QueryRowContext(t.Context(),
			`SELECT run_at FROM jobs WHERE kind = 'source.posts.search' AND status = 'queued'`).Scan(&runAtMs); err != nil {
			t.Fatalf("finding retry job: %v", err)
		}
		if got := store.FromMs(runAtMs); !got.Equal(t0.Add(time.Minute)) {
			t.Errorf("run_at = %v, want %v", got, t0.Add(time.Minute))
		}
	})

	t.Run("a fleet error returns error for backoff", func(t *testing.T) {
		e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
			return nil, errors.New("reading the registry: database is locked")
		})
		camp := e.postsCampaign(t, "Unreachable", "need a dev")

		if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "need a dev")); err == nil {
			t.Fatal("HandleSearch on a fleet error = nil, want error")
		}
	})

	t.Run("paused campaign skips search quietly", func(t *testing.T) {
		e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) {
			t.Fatal("searcher should not be called for a paused campaign")
			return nil, nil
		})
		camp := e.postsCampaign(t, "Paused", "need a dev")
		camp.Status = "paused"
		if _, err := e.campaigns.Save(t.Context(), camp, nil, nil); err != nil {
			t.Fatalf("pausing campaign: %v", err)
		}
		if err := e.source.HandleSearch(t.Context(), payloadOf(t, camp.ID, "need a dev")); err != nil {
			t.Fatalf("HandleSearch on paused campaign = %v, want nil", err)
		}
	})

	t.Run("malformed payload fails permanently", func(t *testing.T) {
		e := newEnv(t, func(_ context.Context, _ string) ([]fleetclient.ReadItem, error) { return nil, nil })
		if _, err := e.queue.Enqueue(t.Context(), "source.posts.search", json.RawMessage(`"bad"`)); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
		if _, err := e.queue.RunOnce(t.Context()); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		var status string
		if err := e.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE kind = 'source.posts.search'`).Scan(&status); err != nil {
			t.Fatalf("reading job status: %v", err)
		}
		if status != "dead" {
			t.Errorf("malformed payload status = %q, want dead", status)
		}
	})
}
