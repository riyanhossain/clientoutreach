package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// threadSubjects returns each message's subject and threaded flag in item id.
func (f approvalsFixture) threadSubjects(id int64) ([]string, []bool) {
	f.t.Helper()
	var it approvalItem
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/approvals/%d", id), nil), &it)
	var subjects []string
	var threaded []bool
	for _, m := range it.Messages {
		subjects, threaded = append(subjects, m.Subject), append(threaded, m.Threaded)
	}
	return subjects, threaded
}

func TestApprovalsShowsAFollowUpsSubjectAsAReply(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, ids := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))

	subjects, threaded := f.threadSubjects(itemID)
	want := []string{"Step 1 subject", "Re: Step 1 subject", "Re: Step 1 subject"}
	if fmt.Sprint(subjects) != fmt.Sprint(want) || fmt.Sprint(threaded) != "[false true true]" {
		t.Errorf("subjects %q threaded %v, want %q and [false true true]", subjects, threaded, want)
	}

	f.ok(f.do(http.MethodPost, agentA, fmt.Sprintf("/messages/%d", ids[0]),
		map[string]string{"subject": "Your booking page", "body": "Drafted step 1."}), &approvalItem{})
	subjects, _ = f.threadSubjects(itemID)
	if subjects[1] != "Re: Your booking page" || subjects[2] != "Re: Your booking page" {
		t.Errorf("after editing step 1's subject, steps 2 and 3 show %q, want Re: Your booking page", subjects[1:])
	}
}

func TestApprovalsShowsAFollowUpsOwnSubjectWhenItIsNotThreaded(t *testing.T) {
	tests := []struct {
		name, query string
		step        int // the message the query changes
		want        []string
	}{
		{"step 1 cancelled", `UPDATE messages SET status = 'cancelled' WHERE id = ?`, 0,
			[]string{"Step 1 subject", "Step 2 subject", "Step 3 subject"}},
		{"step 1 rejected", `UPDATE messages SET status = 'rejected' WHERE id = ?`, 0,
			[]string{"Step 1 subject", "Step 2 subject", "Step 3 subject"}},
		{"step 1 on another channel", `UPDATE messages SET channel = 'linkedin' WHERE id = ?`, 0,
			[]string{"Step 1 subject", "Step 2 subject", "Step 3 subject"}},
		{"step 2 already sent", `UPDATE messages SET status = 'sent' WHERE id = ?`, 1,
			[]string{"Step 1 subject", "Step 2 subject", "Re: Step 1 subject"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newApprovalsFixture(t)
			itemID, ids := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
				Website: "https://brightside.example.com"}))
			f.exec(tt.query, ids[tt.step])

			subjects, threaded := f.threadSubjects(itemID)

			if fmt.Sprint(subjects) != fmt.Sprint(tt.want) || threaded[1] {
				t.Errorf("subjects %q threaded %v, want %q and step 2 not threaded", subjects, threaded, tt.want)
			}
		})
	}
}

func TestEditingAThreadedStepKeepsItsStoredSubject(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, ids := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))

	var it approvalItem
	f.ok(f.do(http.MethodPost, agentA, fmt.Sprintf("/messages/%d", ids[1]),
		map[string]string{"subject": "A subject of its own", "body": "A new body."}), &it)

	if it.Messages[1].Subject != "Re: Step 1 subject" || !it.Messages[1].Threaded {
		t.Errorf("step 2 after the edit = %q threaded %v, want Re: Step 1 subject", it.Messages[1].Subject,
			it.Messages[1].Threaded)
	}
	_, ms := f.item(itemID)
	if ms[1].Subject != "Step 2 subject" || ms[1].Body != "A new body."+message.Footer(approvalsProfile) {
		t.Errorf("step 2 stored = %q %q, want its stored subject and the new body", ms[1].Subject, ms[1].Body)
	}
}
