package fleetclient_test

import (
	"encoding/json"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestSummaryPostCountsRoundTrip(t *testing.T) {
	var sent fleetclient.Summary
	sent.Today.Posts, sent.NeedsYou.Posts = 2, 5
	raw, err := json.Marshal(sent)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got fleetclient.Summary
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Today.Posts != 2 || got.NeedsYou.Posts != 5 {
		t.Errorf("round trip gave Today.Posts %d, NeedsYou.Posts %d; want 2 and 5", got.Today.Posts, got.NeedsYou.Posts)
	}

	// A summary from an instance built before R5 has no Posts fields.
	old := `{"Slot":1,"Today":{"LeadsFound":4,"EmailsSent":3},"NeedsYou":{"Approvals":1}}`
	var fromOld fleetclient.Summary
	if err := json.Unmarshal([]byte(old), &fromOld); err != nil {
		t.Fatalf("Unmarshal old summary: %v", err)
	}
	if fromOld.Today.Posts != 0 || fromOld.NeedsYou.Posts != 0 {
		t.Errorf("old summary gave Today.Posts %d, NeedsYou.Posts %d; want zeros", fromOld.Today.Posts, fromOld.NeedsYou.Posts)
	}
	if fromOld.Today.LeadsFound != 4 || fromOld.NeedsYou.Approvals != 1 {
		t.Errorf("old summary lost its counts: %+v", fromOld)
	}
}
