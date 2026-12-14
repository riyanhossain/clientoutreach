package actionlog_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

// The names are copied from architecture §6.1 as literals, not taken from the
// constants, so a constant with a misspelt value fails here.
func TestEveryArchitectureTypeHasAConstant(t *testing.T) {
	l, db, _ := newLog(t)
	names := []string{
		"system.started", "system.stopped", "job.failed", "job.dead", "llm.call",
		"lead.found", "lead.merged", "lead.stage_changed", "lead.scored", "sitecheck.done",
		"enrollment.created", "enrollment.stopped", "draft.created", "draft.escalated",
		"approval.submitted", "approval.approved", "approval.edited", "approval.rejected", "approval.snoozed",
		"send.blocked", "send.attempted", "send.succeeded", "send.failed",
		"reply.received", "reply.classified", "suppression.added",
		"channel.stopped", "channel.resumed", "settings.changed",
	}

	for _, name := range names {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: name}); err != nil {
			t.Errorf("Record(Type %q): %v", name, err)
		}
	}
	if n := countRows(t, db); n != len(names) {
		t.Errorf("actions has %d rows, want %d", n, len(names))
	}
}

// The R3 names, copied from architecture-fleet §13.2 as literals for the same
// reason.
func TestEveryR3TypeHasAConstant(t *testing.T) {
	l, db, _ := newLog(t)
	names := []string{
		"mailbox.added", "mailbox.removed", "mailbox.paused", "mailbox.resumed",
		"preflight.checked", "preflight.test_sent", "preflight.test_confirmed", "mailserver.checked",
		"campaign.trust_changed", "draft.checked",
	}

	for _, name := range names {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: name}); err != nil {
			t.Errorf("Record(Type %q): %v", name, err)
		}
	}
	if n := countRows(t, db); n != len(names) {
		t.Errorf("actions has %d rows, want %d", n, len(names))
	}
}

// The R4 names, copied from architecture-fleet §14.3 as literals for the same
// reason.
func TestEveryR4TypeHasAConstant(t *testing.T) {
	l, db, _ := newLog(t)
	names := []string{
		"strategy.proposed", "strategy.edited", "strategy.approved", "strategy.discarded",
		"strategy.failed", "strategy.applied", "evidence.gathered", "source.searched", "source.page_read",
	}

	for _, name := range names {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: name}); err != nil {
			t.Errorf("Record(Type %q): %v", name, err)
		}
	}
	if n := countRows(t, db); n != len(names) {
		t.Errorf("actions has %d rows, want %d", n, len(names))
	}
}

// The R5 names, copied from architecture-fleet §15.4 as literals for the same
// reason.
func TestEveryR5TypeHasAConstant(t *testing.T) {
	l, db, _ := newLog(t)
	names := []string{
		"post.drafted", "post.approved", "post.edited", "post.rejected",
		"post.cancelled", "post.published", "post.failed",
	}

	for _, name := range names {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: name}); err != nil {
			t.Errorf("Record(Type %q): %v", name, err)
		}
	}
	if n := countRows(t, db); n != len(names) {
		t.Errorf("actions has %d rows, want %d", n, len(names))
	}
}

// The R6 name, copied from architecture-fleet §16.9 as a literal for the same
// reason.
func TestEveryR6TypeHasAConstant(t *testing.T) {
	l, db, _ := newLog(t)
	if _, err := l.Record(t.Context(), actionlog.Entry{Type: "signal.recorded"}); err != nil {
		t.Errorf("Record(Type %q): %v", "signal.recorded", err)
	}
	if n := countRows(t, db); n != 1 {
		t.Errorf("actions has %d rows, want 1", n)
	}
}

// The R7 names, copied from architecture-fleet §17.5 as literals for the same
// reason.
func TestR7ActionTypesAreKnown(t *testing.T) {
	l, db, _ := newLog(t)
	names := []string{
		"experiment.started", "experiment.ended", "review.written",
		"suggestion.made", "suggestion.applied", "suggestion.dismissed", "suggestion.stale",
	}

	for _, name := range names {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: name}); err != nil {
			t.Errorf("Record(Type %q): %v", name, err)
		}
	}
	if n := countRows(t, db); n != len(names) {
		t.Errorf("actions has %d rows, want %d", n, len(names))
	}
}

// The R9 names, copied from architecture-r9 §10 as literals for the same
// reason.
func TestR9ActionTypesAreKnown(t *testing.T) {
	l, db, _ := newLog(t)
	names := []string{"alert.emailed", "lead.verified"}

	for _, name := range names {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: name}); err != nil {
			t.Errorf("Record(Type %q): %v", name, err)
		}
	}
	if n := countRows(t, db); n != len(names) {
		t.Errorf("actions has %d rows, want %d", n, len(names))
	}
}

// The R10 name, copied from architecture-r10 §10 as a literal for the same
// reason.
func TestEveryR10TypeHasAConstant(t *testing.T) {
	l, db, _ := newLog(t)
	if _, err := l.Record(t.Context(), actionlog.Entry{Type: "lead.noted"}); err != nil {
		t.Errorf("Record(Type %q): %v", "lead.noted", err)
	}
	if n := countRows(t, db); n != 1 {
		t.Errorf("actions has %d rows, want 1", n)
	}
}
