package leads_test

import (
	"errors"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// newLeadAt returns a lead moved to stage st by the owner.
func (e env) newLeadAt(t *testing.T, st leads.Stage) int64 {
	t.Helper()
	l, _ := e.upsert(t, business("Example", "https://example.com", "osm:node/1"))
	if st != leads.StageFound {
		if err := e.svc.SetStage(t.Context(), l.ID, st, "manual: setup"); err != nil {
			t.Fatalf("moving to %s: %v", st, err)
		}
	}
	return l.ID
}

func (e env) stage(t *testing.T, id int64) leads.Stage {
	t.Helper()
	l, err := e.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}
	return l.Stage
}

func TestStageMovesForwardAndSkips(t *testing.T) {
	e := newEnv(t)
	id := e.newLeadAt(t, leads.StageFound)

	for _, to := range []leads.Stage{leads.StageQualified, leads.StageReplied, leads.StageWon} {
		if err := e.svc.SetStage(t.Context(), id, to, "test"); err != nil {
			t.Fatalf("moving to %s: %v", to, err)
		}
		if got := e.stage(t, id); got != to {
			t.Errorf("stage = %s, want %s", got, to)
		}
	}
	if n := len(e.actions(t, actionlog.LeadStageChanged)); n != 3 {
		t.Errorf("%d lead.stage_changed actions, want 3", n)
	}
}

func TestStageCannotMoveBackwardWithoutManualCause(t *testing.T) {
	tests := []struct{ from, to leads.Stage }{
		{leads.StageContacted, leads.StageFound},
		{leads.StageWon, leads.StagePositive},
		{leads.StageLost, leads.StageQualified},
		{leads.StageDisqualified, leads.StageContacted},
	}
	for _, tt := range tests {
		t.Run(string(tt.from)+" to "+string(tt.to), func(t *testing.T) {
			e := newEnv(t)
			id := e.newLeadAt(t, tt.from)
			before := len(e.actions(t, actionlog.LeadStageChanged))

			err := e.svc.SetStage(t.Context(), id, tt.to, "reply_received")

			if !errors.Is(err, leads.ErrIllegalStage) {
				t.Errorf("error = %v, want ErrIllegalStage", err)
			}
			if got := e.stage(t, id); got != tt.from {
				t.Errorf("stage = %s, want unchanged %s", got, tt.from)
			}
			if n := len(e.actions(t, actionlog.LeadStageChanged)); n != before {
				t.Errorf("illegal move recorded an action")
			}

			if err := e.svc.SetStage(t.Context(), id, tt.to, "manual: owner corrected it"); err != nil {
				t.Errorf("manual move: %v", err)
			}
			if got := e.stage(t, id); got != tt.to {
				t.Errorf("after manual move stage = %s, want %s", got, tt.to)
			}
		})
	}
}

func TestStageCanAlwaysMoveToAnExitStage(t *testing.T) {
	for _, to := range []leads.Stage{leads.StageLost, leads.StageDisqualified, leads.StageDoNotContact} {
		e := newEnv(t)
		id := e.newLeadAt(t, leads.StageWon)

		if err := e.svc.SetStage(t.Context(), id, to, "bounce"); err != nil {
			t.Errorf("won to %s: %v", to, err)
		}
	}
}

func TestNothingLeavesDoNotContact(t *testing.T) {
	stages := []leads.Stage{
		leads.StageFound, leads.StageQualified, leads.StageContacted, leads.StageReplied, leads.StagePositive,
		leads.StageCallBooked, leads.StageWon, leads.StageLost, leads.StageDisqualified,
	}
	for _, cause := range []string{"reply_received", "manual: owner"} {
		for _, to := range stages {
			e := newEnv(t)
			id := e.newLeadAt(t, leads.StageDoNotContact)

			err := e.svc.SetStage(t.Context(), id, to, cause)

			if !errors.Is(err, leads.ErrIllegalStage) {
				t.Errorf("do_not_contact to %s with cause %q: error = %v, want ErrIllegalStage", to, cause, err)
			}
			if got := e.stage(t, id); got != leads.StageDoNotContact {
				t.Errorf("stage = %s, want do_not_contact", got)
			}
		}
	}
}

func TestStageChangeIsRecordedInSameTransaction(t *testing.T) {
	e := newEnv(t)
	id := e.newLeadAt(t, leads.StageFound)

	if err := e.svc.SetStage(t.Context(), id, leads.StageQualified, "score"); err != nil {
		t.Fatalf("SetStage: %v", err)
	}
	changed := e.actions(t, actionlog.LeadStageChanged)
	if len(changed) != 1 {
		t.Fatalf("%d lead.stage_changed actions, want 1", len(changed))
	}
	want := map[string]any{"from": "found", "to": "qualified", "cause": "score"}
	for k, v := range want {
		if changed[0].Detail[k] != v || changed[0].LeadID != id {
			t.Errorf("detail = %v lead %d, want %v for lead %d", changed[0].Detail, changed[0].LeadID, want, id)
			break
		}
	}

	// When the action cannot be written, the stage must not change either.
	if _, err := e.db.ExecContext(t.Context(), `CREATE TRIGGER fail_stage_action BEFORE INSERT ON actions
		WHEN NEW.type = 'lead.stage_changed' BEGIN SELECT RAISE(ABORT, 'log unavailable'); END`); err != nil {
		t.Fatalf("creating trigger: %v", err)
	}
	if err := e.svc.SetStage(t.Context(), id, leads.StageContacted, "first_contact"); err == nil {
		t.Fatal("SetStage succeeded although its action could not be recorded")
	}
	if got := e.stage(t, id); got != leads.StageQualified {
		t.Errorf("stage = %s after failed record, want qualified", got)
	}
}

func TestSetStageToCurrentStageChangesNothing(t *testing.T) {
	e := newEnv(t)
	id := e.newLeadAt(t, leads.StageReplied)
	before := len(e.actions(t, actionlog.LeadStageChanged))

	if err := e.svc.SetStage(t.Context(), id, leads.StageReplied, "reply_received"); err != nil {
		t.Errorf("SetStage to the current stage: %v", err)
	}
	if n := len(e.actions(t, actionlog.LeadStageChanged)); n != before {
		t.Errorf("staying put recorded an action")
	}
}

func TestSetStageRejectsUnknownStageAndEmptyCause(t *testing.T) {
	e := newEnv(t)
	id := e.newLeadAt(t, leads.StageFound)

	if err := e.svc.SetStage(t.Context(), id, "banana", "test"); err == nil {
		t.Error("SetStage accepted an unknown stage")
	}
	if err := e.svc.SetStage(t.Context(), id, leads.StageQualified, " "); err == nil {
		t.Error("SetStage accepted an empty cause")
	}
	if err := e.svc.SetStage(t.Context(), id+1, leads.StageQualified, "test"); err == nil {
		t.Error("SetStage accepted a missing lead")
	}
}
