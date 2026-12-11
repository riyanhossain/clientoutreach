package pool_test

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPauseStopsAMailboxAndTellsTheOwner(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))

	if err := f.pool.Pause(t.Context(), id, "login_rejected"); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	m := f.get(t, id)
	if m.Status != "paused" || m.PauseReason != "login_rejected" || !m.PausedAt.Equal(start) {
		t.Errorf("after Pause: status %q, reason %q, paused at %v", m.Status, m.PauseReason, m.PausedAt)
	}
	want := []string{"mailbox.added", "mailbox.paused login_rejected"}
	if got := f.actions(t); !slices.Equal(got, want) {
		t.Errorf("actions = %v, want %v", got, want)
	}
	alerts, err := f.notify.List(t.Context(), true)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	if len(alerts) != 1 || !strings.Contains(alerts[0].Title, "outreach@example.com") ||
		!strings.Contains(alerts[0].Body, "rejected the login") {
		t.Errorf("alerts = %+v, want one naming the mailbox and why in plain words", alerts)
	}
}

func TestEveryPauseReasonIsToldInPlainWords(t *testing.T) {
	for reason, words := range map[string]string{
		"bounces":            "bounced",
		"stop_requests":      "asked it to stop",
		"refused":            "as spam",
		"server_refused":     "from your mail server",
		"blocklisted":        "blocklist",
		"login_rejected":     "rejected the login",
		"sender_refused":     "refused to send",
		"server_unreachable": "could not be reached",
	} {
		t.Run(reason, func(t *testing.T) {
			f := newFixture(t)
			if err := f.pool.Pause(t.Context(), f.add(t, gmail("outreach@example.com")), reason); err != nil {
				t.Fatalf("Pause: %v", err)
			}
			alerts, err := f.notify.List(t.Context(), true)
			if err != nil || len(alerts) != 1 || !strings.Contains(alerts[0].Body, words) {
				t.Errorf("alerts = %+v, %v; want one saying %q", alerts, err, words)
			}
		})
	}
}

func TestResumeReturnsAPausedMailboxToThePool(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	if err := f.pool.Pause(t.Context(), id, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	f.clock.Advance(time.Hour)

	if err := f.pool.Resume(t.Context(), id); err != nil {
		t.Fatalf("Resume: %v", err)
	}

	m := f.get(t, id)
	if m.Status != "ok" || m.PauseReason != "" || !m.ResumedAt.Equal(start.Add(time.Hour)) || !m.PausedAt.Equal(start) {
		t.Errorf("after Resume: status %q, reason %q, paused at %v, resumed at %v",
			m.Status, m.PauseReason, m.PausedAt, m.ResumedAt)
	}
	want := []string{"mailbox.added", "mailbox.paused bounces", "mailbox.resumed"}
	if got := f.actions(t); !slices.Equal(got, want) {
		t.Errorf("actions = %v, want %v", got, want)
	}
}

func TestPauseAndResumeLeaveOtherStatusesAlone(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	paused := f.add(t, gmail("paused@example.com"))
	removed := f.add(t, gmail("removed@example.com"))
	ok := f.add(t, gmail("ok@example.com"))
	if err := f.pool.Pause(ctx, paused, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := f.pool.Remove(ctx, removed); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	before := f.actions(t)

	for _, err := range []error{
		f.pool.Pause(ctx, paused, "stop_requests"), // the first reason stands
		f.pool.Pause(ctx, removed, "bounces"),
		f.pool.Resume(ctx, removed),
		f.pool.Resume(ctx, ok),
	} {
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	}

	for id, want := range map[int64]string{paused: "paused bounces", removed: "removed ", ok: "ok "} {
		if m := f.get(t, id); m.Status+" "+m.PauseReason != want {
			t.Errorf("mailbox %d is %q %q, want %q", id, m.Status, m.PauseReason, want)
		}
	}
	if got := f.actions(t); !slices.Equal(got, before) {
		t.Errorf("actions = %v, want no more than %v", got, before)
	}
}
