package web_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func TestPauseSetsSettingAndRecordsAction(t *testing.T) {
	f := newFixture(t)

	resp := f.post(t, "/pause", f.sameOrigin("/costs"), "")

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/costs" {
		t.Errorf("response = %d to %q, want %d back to /costs", resp.StatusCode, resp.Header.Get("Location"), http.StatusSeeOther)
	}
	if !f.paused(t) {
		t.Error("paused = false after POST /pause")
	}
	assertSettingsChanged(t, f, true)
}

func TestResumeClearsSettingAndRecordsAction(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "paused", true); err != nil {
		t.Fatalf("pausing: %v", err)
	}

	resp := f.post(t, "/resume", f.sameOrigin("/system"), "")

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/system" {
		t.Errorf("response = %d to %q, want %d back to /system", resp.StatusCode, resp.Header.Get("Location"), http.StatusSeeOther)
	}
	if f.paused(t) {
		t.Error("paused = true after POST /resume")
	}
	assertSettingsChanged(t, f, false)
}

func TestPauseLeavesSettingUnchangedWhenActionFails(t *testing.T) {
	f := newFixture(t)
	_, err := f.db.ExecContext(t.Context(), `CREATE TRIGGER test_actions_refused BEFORE INSERT ON actions
		BEGIN SELECT RAISE(ABORT, 'test: actions refused'); END`)
	if err != nil {
		t.Fatalf("creating trigger: %v", err)
	}

	resp := f.post(t, "/pause", f.sameOrigin("/costs"), "")

	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusInternalServerError)
	}
	if f.paused(t) {
		t.Error("paused = true although its settings.changed action was not recorded")
	}
}

func TestPausedPageShowsBannerWithResumeButton(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "paused", true); err != nil {
		t.Fatalf("pausing: %v", err)
	}

	body := f.get(t, "/system")

	for _, want := range []string{`class="notice paused"`, `action="/resume"`, "Paused."} {
		if !strings.Contains(body, want) {
			t.Errorf("paused page lacks %q", want)
		}
	}
	if strings.Contains(body, `action="/pause"`) {
		t.Error("paused page still offers the Pause button")
	}
}

func TestRunningPageShowsPauseButtonWithoutBanner(t *testing.T) {
	f := newFixture(t)

	body := f.get(t, "/costs")

	if !strings.Contains(body, `action="/pause"`) {
		t.Error("running page lacks the Pause button")
	}
	if strings.Contains(body, `class="notice paused"`) || strings.Contains(body, `action="/resume"`) {
		t.Error("running page shows the Paused banner")
	}
}

func assertSettingsChanged(t *testing.T, f fixture, value bool) {
	t.Helper()
	entries, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SettingsChanged}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d settings.changed actions, want 1", len(entries))
	}
	if d := entries[0].Detail; d["key"] != "paused" || d["value"] != value {
		t.Errorf("detail = %v, want key paused and value %v", d, value)
	}
}
