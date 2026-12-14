package leads_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestAddNoteRecordsLeadNotedWithItsText(t *testing.T) {
	e := newEnv(t)
	id := e.newLeadAt(t, leads.StageReplied)
	before, err := e.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}
	e.clock.Advance(time.Hour)

	if err := e.svc.AddNote(t.Context(), id, "Called them.\nThey asked for a price."); err != nil {
		t.Fatalf("AddNote: %v", err)
	}

	got := e.actions(t, actionlog.LeadNoted)
	if len(got) != 1 || got[0].LeadID != id || got[0].Detail["text"] != "Called them.\nThey asked for a price." {
		t.Fatalf("lead.noted = %+v, want one for lead %d with the text", got, id)
	}
	after, err := e.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}
	if after.Stage != before.Stage || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("after a note the lead is %s, updated %v; want %s, updated %v",
			after.Stage, after.UpdatedAt, before.Stage, before.UpdatedAt)
	}
}

func TestAddNoteForNoSuchLeadRecordsNothing(t *testing.T) {
	e := newEnv(t)

	err := e.svc.AddNote(t.Context(), 999, "Called them.")

	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("AddNote(999) = %v, want sql.ErrNoRows", err)
	}
	if n := e.count(t, "actions"); n != 0 {
		t.Errorf("actions has %d rows, want 0", n)
	}
}
