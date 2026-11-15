package llm_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

func TestSpendSinceSumsCallsAtOrAfterTime(t *testing.T) {
	db := storetest.New(t)
	since := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at    time.Time
		micro int64
	}{
		{since.Add(-time.Millisecond), 1000},
		{since, 300},
		{since.Add(time.Hour), 45},
	} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO llm_calls
			(at, task, model, prompt_id, prompt_version, input_tokens, output_tokens, cost_micros, duration_ms, status, error)
			VALUES (?, 'score', 'example/model', 'p', 1, 0, 0, ?, 0, 'ok', '')`, store.Ms(c.at), c.micro)
		if err != nil {
			t.Fatalf("inserting call: %v", err)
		}
	}

	got, err := llm.SpendSince(t.Context(), db, since)
	if err != nil {
		t.Fatalf("SpendSince: %v", err)
	}
	if got != 345 {
		t.Errorf("SpendSince = %d, want 345", got)
	}
}

func TestSpendSinceIsZeroWithNoCalls(t *testing.T) {
	got, err := llm.SpendSince(t.Context(), storetest.New(t), time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC))
	if err != nil || got != 0 {
		t.Errorf("SpendSince = %d, %v; want 0, nil", got, err)
	}
}
