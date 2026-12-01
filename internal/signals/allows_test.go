package signals_test

import "testing"

const (
	signalPost = "https://example.com/posts/1" // the address every signal here carries
	otherPost  = "https://example.com/posts/2"
	handle     = "in/example"
)

// The table of architecture-fleet §16.7: each signal kind against each action,
// and actions no signal allows.
func TestAllowsFollowsTheSignalTable(t *testing.T) {
	tests := []struct {
		kind, action, target string
		want                 bool
	}{
		{"intent_post", "comment", signalPost, true},
		{"intent_post", "comment", otherPost, false},
		{"intent_post", "connect", handle, true},
		{"intent_post", "message", handle, false},
		{"comment_reply", "comment", signalPost, false},
		{"comment_reply", "connect", handle, true},
		{"comment_reply", "message", handle, false},
		{"connection_accepted", "comment", signalPost, false},
		{"connection_accepted", "connect", handle, false},
		{"connection_accepted", "message", handle, true},
		{"message", "comment", signalPost, false},
		{"message", "connect", handle, false},
		{"message", "message", handle, true},
		{"intent_post", "post", signalPost, false},
		{"message", "", handle, false},
	}
	for _, tt := range tests {
		t.Run(tt.kind+" allows "+tt.action+" "+tt.target, func(t *testing.T) {
			f := newFixture(t)
			leadID := f.newLead(t, handle)
			sg := intentPost(leadID, "urn:li:activity:1", found)
			sg.Kind = tt.kind
			f.record(t, sg)

			got, err := f.signals.Allows(t.Context(), leadID, "linkedin", tt.action, tt.target)
			if err != nil {
				t.Fatalf("Allows: %v", err)
			}
			if got != tt.want {
				t.Errorf("Allows(%s, %s) after a %s = %v, want %v", tt.action, tt.target, tt.kind, got, tt.want)
			}
		})
	}
}

func TestAllowsCountsOnlyTheLeadsSignalsOnTheChannel(t *testing.T) {
	f := newFixture(t)
	leadID, other := f.newLead(t, handle), f.newLead(t, "in/other")
	f.record(t, intentPost(other, "urn:li:activity:1", found))
	elsewhere := intentPost(leadID, "urn:li:activity:2", found)
	elsewhere.Channel = "othernetwork"
	f.record(t, elsewhere)

	for _, action := range []string{"comment", "connect"} {
		got, err := f.signals.Allows(t.Context(), leadID, "linkedin", action, signalPost)
		if err != nil {
			t.Fatalf("Allows: %v", err)
		}
		if got {
			t.Errorf("Allows(%s) on linkedin = true from another lead's signal or another channel's", action)
		}
	}
}
