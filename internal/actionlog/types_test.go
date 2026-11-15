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
