package strategy_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestOwnerEditMakesNewVersion(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	first := e.propose(t)
	changed := emailSection()
	changed.DailyVolume = 30
	changed.Angles = append(changed.Angles, "Open with a clinic of the same size")

	v := e.edit(t, first.ID, changed)

	if v.ID == first.ID || v.Version != 2 || v.Status != "proposed" || v.Origin != "owner" || v.BasedOn != first.ID {
		t.Errorf("edit = id %d, version %d, %s, origin %s, based on %d; want a new proposed version 2 by the owner based on %d",
			v.ID, v.Version, v.Status, v.Origin, v.BasedOn, first.ID)
	}
	if !reflect.DeepEqual(v.Sections, []strategy.Section{changed}) {
		t.Errorf("sections = %+v, want the owner's", v.Sections)
	}
	if got := e.get(t, first.ID); !reflect.DeepEqual(got, first) {
		t.Errorf("the version edited changed: %+v, want %+v", got, first)
	}
	edited := e.actions(t, actionlog.StrategyEdited)
	if len(edited) != 1 || edited[0].Detail["strategy_id"] != float64(v.ID) || edited[0].Detail["version"] != 2.0 {
		t.Errorf("strategy.edited actions = %+v, want one naming version 2", edited)
	}
	latest, ok, err := e.svc.Latest(t.Context())
	if err != nil || !ok || latest.ID != v.ID {
		t.Errorf("Latest = %d, %v, %v; want the edit", latest.ID, ok, err)
	}
	list, err := e.svc.List(t.Context())
	if err != nil || len(list) != 2 || list[0].ID != v.ID {
		t.Errorf("List = %d versions, %v; want two, newest first", len(list), err)
	}
}

func TestEditWithProblemsCreatesNothing(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	first := e.propose(t)
	bad := emailSection()
	bad.Steps = nil

	_, err := e.svc.Edit(t.Context(), first.ID, []strategy.Section{bad})

	if err == nil || !strings.Contains(err.Error(), "step") {
		t.Errorf("Edit error = %v, want one naming the missing steps", err)
	}
	if list, _ := e.svc.List(t.Context()); len(list) != 1 {
		t.Errorf("%d versions, want only the first", len(list))
	}
	if edited := e.actions(t, actionlog.StrategyEdited); len(edited) != 0 {
		t.Errorf("%d strategy.edited actions, want none", len(edited))
	}
}

func TestDiscardEndsAProposedVersion(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	v := e.propose(t)

	if err := e.svc.Discard(t.Context(), v.ID); err != nil {
		t.Fatalf("Discard: %v", err)
	}

	got := e.get(t, v.ID)
	if got.Status != "discarded" || !got.DecidedAt.Equal(t0) {
		t.Errorf("version = %s, decided %v; want discarded at %v", got.Status, got.DecidedAt, t0)
	}
	if n := len(e.actions(t, actionlog.StrategyDiscarded)); n != 1 {
		t.Errorf("%d strategy.discarded actions, want 1", n)
	}
	if err := e.svc.Discard(t.Context(), v.ID); err == nil {
		t.Error("discarding a discarded version succeeded")
	}
	if err := e.svc.Approve(t.Context(), v.ID); err == nil {
		t.Error("approving a discarded version succeeded")
	}
}

func TestApproveTakesOnlyAProposedVersion(t *testing.T) {
	e := newEnv(t, nil)
	e.model.FailNext(errors.New("the provider answered 400"))
	failed := e.propose(t)
	approved := e.edit(t, 0, emailSection())
	e.approve(t, approved.ID)

	for _, id := range []int64{failed.ID, approved.ID} {
		if err := e.svc.Approve(t.Context(), id); err == nil {
			t.Errorf("approving version %d, which is %s, succeeded", id, e.get(t, id).Status)
		}
	}
	if n := len(e.actions(t, actionlog.StrategyApproved)); n != 1 {
		t.Errorf("%d strategy.approved actions, want 1", n)
	}
}
