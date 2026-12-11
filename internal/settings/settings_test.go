package settings_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// errRollback is what a test's InTx callback returns to roll back.
var errRollback = errors.New("roll back")

func newStore(t *testing.T) *settings.Store {
	t.Helper()
	return settings.New(storetest.New(t))
}

func TestGetReturnsDefaultWhenUnset(t *testing.T) {
	type emailRamp struct{ StartPerDay, EndPerDay, Days int }
	tests := []struct {
		key  string
		dest any // a pointer to the key's Go type
		want any
	}{
		{"paused", new(bool), false},
		{"working_hours", new(settings.WorkingHours), settings.WorkingHours{
			Timezone: "Local", StartHour: 9, EndHour: 17,
			Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
		}},
		{"caps", new([]settings.Cap), []settings.Cap{
			{Channel: "email", Action: "first_contact", PerDay: 20},
			{Channel: "email", Action: "follow_up", PerDay: 40},
			{Channel: "email", Action: "reply", PerDay: 40},
		}},
		{"email_ramp", new(emailRamp), emailRamp{StartPerDay: 5, EndPerDay: 20, Days: 21}},
		{"ramp_started_at", new(time.Time), time.Time{}},
		{"llm_models", new(map[string]string), map[string]string{}},
		{"llm_daily_budget_micros", new(int64), int64(1_000_000)},
		{"send_without_review", new(bool), false},
		{"follow_up_not_now_days", new(int), 60},
		{"owner_profile", new(settings.OwnerProfile), settings.OwnerProfile{}},
		{"inbox_cursor_at", new(time.Time), time.Time{}},
	}
	s := newStore(t)
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if err := s.Get(t.Context(), tt.key, tt.dest); err != nil {
				t.Fatalf("Get(%q): %v", tt.key, err)
			}
			got := reflect.ValueOf(tt.dest).Elem().Interface()
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Get(%q) = %#v, want %#v", tt.key, got, tt.want)
			}
		})
	}
}

func TestGetRejectsUnknownKey(t *testing.T) {
	var v bool
	if err := newStore(t).Get(t.Context(), "no_such_key", &v); err == nil {
		t.Fatal("Get with an unknown key returned no error")
	}
}

func TestSetRejectsUnknownKey(t *testing.T) {
	if err := newStore(t).Set(t.Context(), "no_such_key", true); err == nil {
		t.Fatal("Set with an unknown key returned no error")
	}
}

func TestSetRejectsWrongType(t *testing.T) {
	s := newStore(t)
	if err := s.Set(t.Context(), "caps", "twenty"); err == nil {
		t.Fatal("Set(caps, string) returned no error")
	}
	got, err := s.CapFor(t.Context(), "email", "first_contact")
	if err != nil {
		t.Fatalf("CapFor: %v", err)
	}
	if got != 20 {
		t.Errorf("CapFor after a rejected Set = %d, want the default 20", got)
	}
}

func TestSetThenGetReturnsStoredValue(t *testing.T) {
	s := newStore(t)
	if err := s.Set(t.Context(), "paused", true); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := s.Set(t.Context(), "follow_up_not_now_days", 30); err != nil {
		t.Fatalf("Set: %v", err)
	}
	paused, err := s.Paused(t.Context())
	if err != nil {
		t.Fatalf("Paused: %v", err)
	}
	var days int
	if err := s.Get(t.Context(), "follow_up_not_now_days", &days); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !paused || days != 30 {
		t.Errorf("got paused=%v days=%d, want true and 30", paused, days)
	}
}

func TestCapForDefaults(t *testing.T) {
	tests := []struct {
		action string
		want   int
	}{
		{"first_contact", 20},
		{"follow_up", 40},
		{"reply", 40},
		{"post", 0},
	}
	s := newStore(t)
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			got, err := s.CapFor(t.Context(), "email", tt.action)
			if err != nil {
				t.Fatalf("CapFor: %v", err)
			}
			if got != tt.want {
				t.Errorf("CapFor(email, %s) = %d, want %d", tt.action, got, tt.want)
			}
		})
	}
}

// An owner who saved caps before R6 has no LinkedIn entries. A stored entry
// still wins over the default, and an email pair the owner left out has none.
func TestCapForFallsBackToTheDefaultForLinkedIn(t *testing.T) {
	s := newStore(t)
	if got, err := s.CapFor(t.Context(), "linkedin", "message"); err != nil || got != 15 {
		t.Errorf("CapFor(linkedin, message) with no caps saved = %d, %v, want 15", got, err)
	}
	err := s.Set(t.Context(), "caps", []settings.Cap{
		{Channel: "email", Action: "first_contact", PerDay: 30},
		{Channel: "linkedin", Action: "message", PerDay: 3},
	})
	if err != nil {
		t.Fatalf("Set(caps): %v", err)
	}
	tests := []struct {
		channel, action string
		want            int
	}{
		{"email", "first_contact", 30},
		{"email", "follow_up", 0},
		{"linkedin", "comment", 10},
		{"linkedin", "connect", 10},
		{"linkedin", "message", 3},
		{"linkedin", "first_contact", 0},
		{"x", "comment", 0},
	}
	for _, tt := range tests {
		got, err := s.CapFor(t.Context(), tt.channel, tt.action)
		if err != nil {
			t.Fatalf("CapFor(%s, %s): %v", tt.channel, tt.action, err)
		}
		if got != tt.want {
			t.Errorf("CapFor(%s, %s) = %d, want %d", tt.channel, tt.action, got, tt.want)
		}
	}
}

func TestANewAgentHasItOff(t *testing.T) {
	s := newStore(t)
	on, err := s.SendWithoutReview(t.Context())
	if err != nil {
		t.Fatalf("SendWithoutReview: %v", err)
	}
	if on {
		t.Fatal("send_without_review is on for a new agent, want off")
	}
	if err := s.Set(t.Context(), "send_without_review", true); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if on, err := s.SendWithoutReview(t.Context()); err != nil || !on {
		t.Errorf("SendWithoutReview after setting it on = %v, %v; want true", on, err)
	}
}

func TestAutoModeIsNoLongerASetting(t *testing.T) {
	var modes map[string]bool
	if err := newStore(t).Get(t.Context(), "auto_mode", &modes); err == nil {
		t.Error("Get(auto_mode) returned no error, want an unknown setting")
	}
}

// TestNoJobOrRouteButTheOwnersTurnsItOn reads the module's code and
// migrations: only the settings package and the owner's settings route name
// the key, and only Set writes the settings table, so no job, migration or
// import can turn it on.
func TestNoJobOrRouteButTheOwnersTurnsItOn(t *testing.T) {
	root := filepath.Join("..", "..")
	var naming, writing []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "web" || d.Name() == "docs" || strings.HasPrefix(d.Name(), ".")) && p != root {
			return filepath.SkipDir
		}
		if d.IsDir() || strings.HasSuffix(p, "_test.go") || (filepath.Ext(p) != ".go" && filepath.Ext(p) != ".sql") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		for line := range strings.Lines(string(b)) {
			// A JSON tag names the field the route reads, not a write.
			if strings.Contains(line, `"send_without_review"`) && !strings.Contains(line, `json:"`) {
				naming = append(naming, filepath.ToSlash(rel))
			}
			if strings.Contains(strings.ToUpper(line), "INTO SETTINGS") || strings.Contains(strings.ToUpper(line), "UPDATE SETTINGS") {
				writing = append(writing, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reading the module: %v", err)
	}
	wantNaming := []string{"internal/api/approvals_setting.go", "internal/settings/defaults.go", "internal/settings/settings.go"}
	if !reflect.DeepEqual(naming, wantNaming) {
		t.Errorf("files naming send_without_review = %v, want %v", naming, wantNaming)
	}
	if want := []string{"internal/settings/settings.go"}; !reflect.DeepEqual(writing, want) {
		t.Errorf("files writing the settings table = %v, want %v", writing, want)
	}
}

func TestModelForUnsetReturnsErrNoModel(t *testing.T) {
	_, err := newStore(t).ModelFor(t.Context(), "draft")
	if !errors.Is(err, settings.ErrNoModel) {
		t.Fatalf("ModelFor = %v, want ErrNoModel", err)
	}
}

func TestModelForReturnsTheTasksModel(t *testing.T) {
	s := newStore(t)
	if err := s.Set(t.Context(), "llm_models", map[string]string{"draft": "example/model-a"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := s.ModelFor(t.Context(), "draft")
	if err != nil {
		t.Fatalf("ModelFor: %v", err)
	}
	if got != "example/model-a" {
		t.Errorf("ModelFor(draft) = %q, want example/model-a", got)
	}
}

func TestDailyBudgetMicrosDefault(t *testing.T) {
	got, err := newStore(t).DailyBudgetMicros(t.Context())
	if err != nil {
		t.Fatalf("DailyBudgetMicros: %v", err)
	}
	if got != 1_000_000 {
		t.Errorf("DailyBudgetMicros = %d, want 1000000", got)
	}
}

func TestWorkingHoursValidation(t *testing.T) {
	weekdays := []time.Weekday{time.Monday}
	tests := []struct {
		name  string
		hours settings.WorkingHours
		ok    bool
	}{
		{"default shape", settings.WorkingHours{Timezone: "Local", StartHour: 9, EndHour: 17, Weekdays: weekdays}, true},
		{"named timezone", settings.WorkingHours{Timezone: "America/Chicago", StartHour: 0, EndHour: 24, Weekdays: weekdays}, true},
		{"start after end", settings.WorkingHours{Timezone: "Local", StartHour: 18, EndHour: 9, Weekdays: weekdays}, false},
		{"start equals end", settings.WorkingHours{Timezone: "Local", StartHour: 9, EndHour: 9, Weekdays: weekdays}, false},
		{"negative start", settings.WorkingHours{Timezone: "Local", StartHour: -1, EndHour: 9, Weekdays: weekdays}, false},
		{"end past midnight", settings.WorkingHours{Timezone: "Local", StartHour: 9, EndHour: 25, Weekdays: weekdays}, false},
		{"no weekdays", settings.WorkingHours{Timezone: "Local", StartHour: 9, EndHour: 17}, false},
		{"unknown timezone", settings.WorkingHours{Timezone: "Mars/Olympus_Mons", StartHour: 9, EndHour: 17, Weekdays: weekdays}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore(t)
			err := s.Set(t.Context(), "working_hours", tt.hours)
			if tt.ok != (err == nil) {
				t.Fatalf("Set(working_hours) error = %v, want ok=%v", err, tt.ok)
			}
			if !tt.ok {
				return
			}
			got, err := s.WorkingHours(t.Context())
			if err != nil {
				t.Fatalf("WorkingHours: %v", err)
			}
			if !reflect.DeepEqual(got, tt.hours) {
				t.Errorf("WorkingHours = %#v, want %#v", got, tt.hours)
			}
		})
	}
}

func TestWithTxSetRollsBackWithTransaction(t *testing.T) {
	db := storetest.New(t)
	s := settings.New(db)
	if err := s.Set(t.Context(), "llm_daily_budget_micros", 2_000_000); err != nil {
		t.Fatalf("Set: %v", err)
	}

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		if err := s.WithTx(tx).Set(t.Context(), "llm_daily_budget_micros", 5_000_000); err != nil {
			return err
		}
		return errRollback
	})

	if !errors.Is(err, errRollback) {
		t.Fatalf("InTx = %v, want errRollback", err)
	}
	got, err := s.DailyBudgetMicros(t.Context())
	if err != nil {
		t.Fatalf("DailyBudgetMicros: %v", err)
	}
	if got != 2_000_000 {
		t.Errorf("DailyBudgetMicros = %d after rollback, want the old 2000000", got)
	}
}

func TestWithTxSetCommitsWithTransaction(t *testing.T) {
	db := storetest.New(t)
	s := settings.New(db)

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		return s.WithTx(tx).Set(t.Context(), "llm_daily_budget_micros", 5_000_000)
	})

	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	got, err := s.DailyBudgetMicros(t.Context())
	if err != nil {
		t.Fatalf("DailyBudgetMicros: %v", err)
	}
	if got != 5_000_000 {
		t.Errorf("DailyBudgetMicros = %d after commit, want 5000000", got)
	}
}
