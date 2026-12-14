package drafting_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func TestBothDraftPromptsSayFollowUpsAreReplies(t *testing.T) {
	const rule = "Steps after the first are sent as replies in the same email thread, under step 1's subject"
	noBrief := newDefaultEnv(t, reply(t, cleanSteps()))
	withBrief, quoteID := newBriefEnv(t, false)
	tests := []struct {
		name    string
		e       env
		version int
	}{
		{"without a brief", noBrief, 3},
		{"with a brief", withBrief.withReplies(briefReply(t, quoteID, cleanSteps())), 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.e.mustRun(t)

			reqs := tt.e.llm.Requests()
			if len(reqs) == 0 || reqs[0].PromptVersion != tt.version || !strings.Contains(reqs[0].System, rule) {
				t.Fatalf("draft request = %+v, want version %d stating %q", reqs, tt.version, rule)
			}
			ms, err := tt.e.messages.ListByEnrollment(t.Context(), tt.e.enrollment.ID)
			if err != nil || len(ms) != 3 {
				t.Fatalf("messages = %d (%v), want 3", len(ms), err)
			}
			for _, m := range ms {
				if m.PromptVersion != tt.version || m.Subject == "" {
					t.Errorf("step %d: version %d subject %q, want version %d and a subject", m.StepNo,
						m.PromptVersion, m.Subject, tt.version)
				}
			}
			for _, a := range tt.e.actions(t, actionlog.DraftCreated) {
				if a.PromptVersion != tt.version {
					t.Errorf("draft.created version = %d, want %d", a.PromptVersion, tt.version)
				}
			}
		})
	}
}
