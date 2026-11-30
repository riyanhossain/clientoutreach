package summary_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSummaryCountsWaitingStrategies(t *testing.T) {
	e := newEnv(t)
	addVersion := func(version int, status, origin string) {
		var decided any
		if status == "approved" || status == "superseded" || status == "discarded" {
			decided = store.Ms(t0)
		}
		e.exec(t, `INSERT INTO strategies (version, status, origin, dictated_text, sections_json, missing_json,
			fail_reason, created_at, decided_at) VALUES (?, ?, ?, 'secret dictated brief', '[{"who":"Clinic owners"}]',
			'["missing detail"]', 'bad json from model', ?, ?)`, version, status, origin, store.Ms(yesterday), decided)
	}

	if got := e.now(t).Strategy; got.Approved || got.Waiting != 0 {
		t.Fatalf("empty Strategy = %+v, want not approved and 0 waiting", got)
	}

	addVersion(1, "superseded", "bot")
	addVersion(2, "discarded", "owner")
	addVersion(3, "failed", "bot")
	addVersion(4, "writing", "bot")
	addVersion(5, "proposed", "bot")
	addVersion(6, "proposed", "dictated")

	if got := e.now(t).Strategy; got.Approved || got.Waiting != 2 {
		t.Fatalf("before approval Strategy = %+v, want Approved false and Waiting 2", got)
	}

	addVersion(7, "approved", "dictated")
	sum := e.now(t)
	if !sum.Strategy.Approved || sum.Strategy.Waiting != 2 {
		t.Errorf("after approval Strategy = %+v, want Approved true and Waiting 2", sum.Strategy)
	}

	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshalling summary: %v", err)
	}
	for _, forbidden := range []string{"secret dictated brief", "Clinic owners", "missing detail", "bad json from model"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("summary leaked strategy text %q: %s", forbidden, raw)
		}
	}
}
