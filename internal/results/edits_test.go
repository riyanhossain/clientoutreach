package results_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

// editedItem seeds an approval item with a single message for stepNo whose
// drafted (original_body) and final (body) texts are given; pass nil for
// drafted to seed an unedited message.
func (f *fixture) editedItem(stepNo int, drafted any, edited string) int64 {
	lead := f.lead("contacted")
	id := f.exec(`INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
		VALUES ('sequence', ?, 0, 'approved', '', 0)`, lead)
	m := f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
		subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
		classification, created_at) VALUES (?, NULL, 'email', 'out', ?, 'lead@example.com', 'me@example.com',
		'', ?, ?, 'approved', NULL, '', '', 'draft.sequence', 1, '', '', 0)`,
		lead, stepNo, edited, drafted)
	f.exec(`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, id, m)
	return id
}

func TestEditsReturnsTheOwnersEditsOfOneStep(t *testing.T) {
	f := newFixture(t)
	c, other := f.campaign("Austin clinics"), f.campaign("Dallas dentists")

	// Three approved edits of step 2 in the window, at different times.
	f.approved(daysAgo(10), c, f.editedItem(2, "draft old", "edited old"), "sequence", true, "owner")
	f.approved(daysAgo(5), c, f.editedItem(2, "draft mid", "edited mid"), "sequence", true, "owner")
	f.approved(daysAgo(1), c, f.editedItem(2, "draft new", "edited new"), "sequence", true, "owner")

	// Noise that must be excluded:
	// - unedited approval of step 2
	f.approved(daysAgo(2), c, f.editedItem(2, nil, "unchanged"), "sequence", false, "owner")
	// - edited step 1 of the same campaign
	f.approved(daysAgo(2), c, f.editedItem(1, "step 1 draft", "step 1 edited"), "sequence", true, "owner")
	// - edited step 2 of another campaign
	f.approved(daysAgo(2), other, f.editedItem(2, "other draft", "other edited"), "sequence", true, "owner")
	// - rejected edit of step 2 (never sent)
	f.rejected(daysAgo(2), c, f.editedItem(2, "rejected draft", "rejected edited"), "sequence", "too long")
	// - trusted approval (not owner-decided)
	f.approved(daysAgo(2), c, f.editedItem(2, "trusted draft", "trusted edited"), "sequence", true, "trusted")
	// - edit before the window
	f.approved(daysAgo(40), c, f.editedItem(2, "too old draft", "too old edited"), "sequence", true, "owner")

	got, err := f.svc.Edits(t.Context(), c, 2, daysAgo(28), time.Time{}, 2)
	if err != nil {
		t.Fatalf("Edits: %v", err)
	}
	want := []results.Edit{
		{Drafted: "draft new", Edited: "edited new"},
		{Drafted: "draft mid", Edited: "edited mid"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Edits(limit=2) = %+v, want %+v", got, want)
	}

	all, err := f.svc.Edits(t.Context(), c, 2, daysAgo(28), time.Time{}, 10)
	if err != nil {
		t.Fatalf("Edits(limit=10): %v", err)
	}
	wantAll := []results.Edit{
		{Drafted: "draft new", Edited: "edited new"},
		{Drafted: "draft mid", Edited: "edited mid"},
		{Drafted: "draft old", Edited: "edited old"},
	}
	if !reflect.DeepEqual(all, wantAll) {
		t.Fatalf("Edits(limit=10) = %+v, want %+v", all, wantAll)
	}
}
