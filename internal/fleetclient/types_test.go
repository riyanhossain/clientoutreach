package fleetclient_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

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

func TestSummaryCarriesOpenSuggestions(t *testing.T) {
	var sent fleetclient.Summary
	sent.NeedsYou.Suggestions = 3
	raw, err := json.Marshal(sent)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got fleetclient.Summary
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.NeedsYou.Suggestions != 3 {
		t.Errorf("round trip gave NeedsYou.Suggestions %d, want 3", got.NeedsYou.Suggestions)
	}

	// A summary from an instance built before R7 has no Suggestions field.
	old := `{"Slot":1,"NeedsYou":{"Approvals":1,"Posts":2}}`
	var fromOld fleetclient.Summary
	if err := json.Unmarshal([]byte(old), &fromOld); err != nil {
		t.Fatalf("Unmarshal old summary: %v", err)
	}
	if fromOld.NeedsYou.Suggestions != 0 || fromOld.NeedsYou.Approvals != 1 || fromOld.NeedsYou.Posts != 2 {
		t.Errorf("old summary gave NeedsYou %+v, want 1 approval, 2 posts and no suggestions", fromOld.NeedsYou)
	}
}

func TestRefusalIsAnError(t *testing.T) {
	retryAt := time.Date(2026, 12, 1, 9, 35, 0, 0, time.UTC)
	err := fmt.Errorf("leasing: %w", &fleetclient.Refusal{Reason: "lease_held", HolderAgentID: "ag_cccccccccccc", RetryAt: retryAt})

	var r *fleetclient.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("errors.As found no *Refusal in %v", err)
	}
	if r.Reason != "lease_held" || r.HolderAgentID != "ag_cccccccccccc" || !r.RetryAt.Equal(retryAt) {
		t.Errorf("Refusal = %+v, want lease_held by ag_cccccccccccc until %v", r, retryAt)
	}
	if !strings.Contains(err.Error(), "lease_held") {
		t.Errorf("Error() = %q, want it to name the reason", err.Error())
	}
}

func TestBrowserShapesRoundTripAsJSON(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	var summary fleetclient.Summary
	summary.SocialToday.Comments, summary.SocialToday.Connects, summary.SocialToday.Messages = 1, 2, 3

	for _, want := range []any{
		fleetclient.Lease{AgentID: "ag_bbbbbbbbbbbb", ID: "lease-1", ExpiresAt: at},
		fleetclient.Act{AgentID: "ag_bbbbbbbbbbbb", LeaseID: "lease-1", Network: "linkedin", Action: "comment", Handle: "in/example",
			Target: "https://example.com/posts/1", Text: "Happy to help with booking pages.", MessageID: 41},
		fleetclient.ActResult{ExternalID: "urn:li:comment:1"},
		fleetclient.Read{AgentID: "ag_bbbbbbbbbbbb", LeaseID: "lease-1", Network: "linkedin", Kind: "inbox", Since: at},
		[]fleetclient.ReadItem{
			{Kind: "post", URL: "https://example.com/posts/1", AuthorName: "Example Person", AuthorHandle: "in/example",
				Text: "Who builds booking pages?", ExternalID: "urn:li:activity:1", At: at},
			{Kind: "message", AuthorHandle: "in/example", Text: "Thanks.", ExternalID: "m-2", InReplyTo: "m-1",
				At: at, FromSelf: true},
		},
		[]fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: "verification", Shared: true}},
		fleetclient.Refusal{Reason: "lease_held", HolderAgentID: "ag_cccccccccccc", RetryAt: at},
		fleetclient.CheckRequest{AgentID: "ag_bbbbbbbbbbbb", To: "in/example", Channel: "linkedin"},
		fleetclient.Claim{AgentID: "ag_bbbbbbbbbbbb", Channel: "linkedin", Handle: "in/example", At: at},
		summary,
	} {
		raw, err := json.Marshal(want)
		if err != nil {
			t.Fatalf("Marshal %T: %v", want, err)
		}
		got := reflect.New(reflect.TypeOf(want))
		if err := json.Unmarshal(raw, got.Interface()); err != nil {
			t.Fatalf("Unmarshal %T: %v", want, err)
		}
		if !reflect.DeepEqual(got.Elem().Interface(), want) {
			t.Errorf("%T round trip = %+v, want %+v", want, got.Elem().Interface(), want)
		}
	}
}
